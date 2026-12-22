package dashboard

import (
	"math"
	"sort"
	"strconv"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

// Efficiency computes engineering efficiency / DORA-style metrics:
//   - Median & average Lead Time (hours from dev start to completion/testing)
//   - AI First-Pass Rate (% delivered with zero rework / back_count == 0)
//   - Rework Rate & Workflow Attention Rate
//   - Per-model ROI comparison (reqs, completion, first-pass %, average cost per requirement)
func (h *Handler) Efficiency(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询项目范围失败")
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 || days > 365 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days)

	reqQ := h.db.Model(&model.Requirement{}).
		Where("tenant_id = ? AND status != ? AND updated_at >= ?", p.User.TenantID, model.ReqStatusDeleted, since)
	runQ := h.db.Model(&model.WorkflowRun{}).
		Where("tenant_id = ? AND created_at >= ?", p.User.TenantID, since)
	tokQ := h.db.Model(&model.TokenUsageRecord{}).
		Where("tenant_id = ? AND requirement_id > 0 AND recorded_at >= ?", p.User.TenantID, since)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{
				"days": days, "total_completed": 0, "median_lead_time_hours": 0, "avg_lead_time_hours": 0,
				"first_pass_rate_pct": 0, "rework_rate_pct": 0, "attention_rate_pct": 0,
				"total_runs": 0, "attention_runs": 0, "model_roi": []any{},
			})
			return
		}
		reqQ = reqQ.Where("project_id IN ?", ids)
		runQ = runQ.Where("project_id IN ?", ids)
		tokQ = tokQ.Where("project_id IN ?", ids)
	}

	var reqs []model.Requirement
	_ = reqQ.Find(&reqs).Error
	reqMap := make(map[uint64]model.Requirement, len(reqs))
	var leadHours []float64
	var completedCnt, firstPassCnt, reworkCnt int
	for _, r := range reqs {
		reqMap[r.ID] = r
		if r.Status == model.ReqStatusCompleted || r.Status == model.ReqStatusTesting || r.Status == model.ReqStatusPendingRelease {
			completedCnt++
			if r.BackCount == 0 {
				firstPassCnt++
			} else {
				reworkCnt++
			}
			start := r.CreatedAt
			if r.DevStartedAt != nil && !r.DevStartedAt.IsZero() {
				start = *r.DevStartedAt
			}
			end := r.UpdatedAt
			if r.TestedAt != nil && !r.TestedAt.IsZero() {
				end = *r.TestedAt
			} else if r.DevDoneAt != nil && !r.DevDoneAt.IsZero() {
				end = *r.DevDoneAt
			}
			if end.After(start) {
				leadHours = append(leadHours, end.Sub(start).Hours())
			}
		}
	}

	medianLead := 0.0
	avgLead := 0.0
	if len(leadHours) > 0 {
		sort.Float64s(leadHours)
		mid := len(leadHours) / 2
		if len(leadHours)%2 == 1 {
			medianLead = leadHours[mid]
		} else {
			medianLead = (leadHours[mid-1] + leadHours[mid]) / 2.0
		}
		sum := 0.0
		for _, v := range leadHours {
			sum += v
		}
		avgLead = sum / float64(len(leadHours))
	}

	firstPassPct := 0.0
	reworkPct := 0.0
	if completedCnt > 0 {
		firstPassPct = float64(firstPassCnt) * 100.0 / float64(completedCnt)
		reworkPct = float64(reworkCnt) * 100.0 / float64(completedCnt)
	}

	var runs []model.WorkflowRun
	_ = runQ.Select("status").Find(&runs).Error
	totalRuns := len(runs)
	attentionRuns := 0
	for _, wr := range runs {
		if wr.Status == model.WfRunAttention || wr.Status == model.WfRunFailed {
			attentionRuns++
		}
	}
	attentionPct := 0.0
	if totalRuns > 0 {
		attentionPct = float64(attentionRuns) * 100.0 / float64(totalRuns)
	}

	// Per-model ROI table
	type tokRow struct {
		ModelName     string
		RequirementID uint64
		Tokens        int64
		CostCNY       float64
	}
	var tokRows []tokRow
	_ = tokQ.Select("model_name, requirement_id, SUM(input_tokens + output_tokens + cache_read + cache_write5m + cache_write1h) AS tokens, SUM(cost_cny) AS cost_cny").
		Group("model_name, requirement_id").
		Scan(&tokRows).Error

	type modelAgg struct {
		modelName   string
		reqSet      map[uint64]bool
		compSet     map[uint64]bool
		firstSet    map[uint64]bool
		totalTokens int64
		totalCost   float64
	}
	mMap := map[string]*modelAgg{}
	for _, tr := range tokRows {
		mn := tr.ModelName
		if mn == "" {
			mn = "(unknown)"
		}
		a, ok := mMap[mn]
		if !ok {
			a = &modelAgg{
				modelName: mn,
				reqSet:    map[uint64]bool{},
				compSet:   map[uint64]bool{},
				firstSet:  map[uint64]bool{},
			}
			mMap[mn] = a
		}
		a.reqSet[tr.RequirementID] = true
		a.totalTokens += tr.Tokens
		a.totalCost += tr.CostCNY
		if req, exists := reqMap[tr.RequirementID]; exists {
			if req.Status == model.ReqStatusCompleted || req.Status == model.ReqStatusTesting || req.Status == model.ReqStatusPendingRelease {
				a.compSet[tr.RequirementID] = true
				if req.BackCount == 0 {
					a.firstSet[tr.RequirementID] = true
				}
			}
		}
	}

	type roiItem struct {
		ModelName      string  `json:"model_name"`
		ReqCount       int     `json:"req_count"`
		CompletedCount int     `json:"completed_count"`
		FirstPassPct   float64 `json:"first_pass_pct"`
		AvgCostCNY     float64 `json:"avg_cost_cny"`
		TotalCostCNY   float64 `json:"total_cost_cny"`
		TotalTokens    int64   `json:"total_tokens"`
	}
	roiList := make([]roiItem, 0, len(mMap))
	for _, a := range mMap {
		rc := len(a.reqSet)
		cc := len(a.compSet)
		fp := 0.0
		if cc > 0 {
			fp = math.Round(float64(len(a.firstSet))*1000.0/float64(cc)) / 10.0
		}
		avgC := 0.0
		if rc > 0 {
			avgC = math.Round((a.totalCost/float64(rc))*10000) / 10000
		}
		roiList = append(roiList, roiItem{
			ModelName:      a.modelName,
			ReqCount:       rc,
			CompletedCount: cc,
			FirstPassPct:   fp,
			AvgCostCNY:     avgC,
			TotalCostCNY:   math.Round(a.totalCost*10000) / 10000,
			TotalTokens:    a.totalTokens,
		})
	}
	sort.Slice(roiList, func(i, j int) bool { return roiList[i].TotalCostCNY > roiList[j].TotalCostCNY })

	httpx.OK(c, gin.H{
		"days":                   days,
		"total_completed":        completedCnt,
		"median_lead_time_hours": math.Round(medianLead*10) / 10,
		"avg_lead_time_hours":    math.Round(avgLead*10) / 10,
		"first_pass_rate_pct":    math.Round(firstPassPct*10) / 10,
		"rework_rate_pct":        math.Round(reworkPct*10) / 10,
		"attention_rate_pct":     math.Round(attentionPct*10) / 10,
		"total_runs":             totalRuns,
		"attention_runs":         attentionRuns,
		"model_roi":              roiList,
	})
}
