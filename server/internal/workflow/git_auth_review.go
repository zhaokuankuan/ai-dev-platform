package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/secretbox"
	"github.com/gin-gonic/gin"
)

// ResolveGitAuth resolves an ephemeral decrypted git_auth payload for Agent RPC execution.
// Priority: explicit credID -> host_pattern match against gitURL -> nil.
// Decrypted secret is NEVER logged or persisted to disk by the server.
func (s *Service) ResolveGitAuth(tenantID, credID uint64, gitURL string) map[string]any {
	if s == nil || s.db == nil {
		return nil
	}
	var cred model.GitCredential
	found := false
	if credID > 0 {
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, credID).First(&cred).Error == nil {
			found = true
		}
	}
	if !found && strings.TrimSpace(gitURL) != "" {
		host := extractGitHost(gitURL)
		if host != "" {
			var all []model.GitCredential
			_ = s.db.Where("tenant_id = ?", tenantID).Order("id DESC").Find(&all).Error
			for _, item := range all {
				pat := strings.ToLower(strings.TrimSpace(item.HostPattern))
				if pat != "" && (pat == host || strings.HasSuffix(host, "."+pat) || strings.Contains(host, pat)) {
					cred = item
					found = true
					break
				}
			}
		}
	}
	if !found || strings.TrimSpace(cred.SecretEnc) == "" {
		return nil
	}
	plain, err := secretbox.DecryptAESGCM(s.SecretKey, cred.SecretEnc)
	if err != nil || strings.TrimSpace(plain) == "" {
		return nil
	}
	return map[string]any{
		"auth_type": cred.AuthType,
		"username":  cred.Username,
		"secret":    plain,
	}
}

func extractGitHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil {
			return strings.ToLower(u.Hostname())
		}
	}
	// Handle SCP-style SSH URL: git@gitlab.company.com:group/repo.git
	if at := strings.Index(raw, "@"); at >= 0 {
		rest := raw[at+1:]
		if colon := strings.Index(rest, ":"); colon > 0 {
			return strings.ToLower(strings.TrimSpace(rest[:colon]))
		}
	}
	return ""
}

// ==================== 1.2 In-Platform Code Review Approval Gate ====================

func decodeCodeReview(cr *model.CodeReviewRequest) {
	if cr == nil {
		return
	}
	if strings.TrimSpace(cr.ChangedFilesJSON) != "" {
		_ = json.Unmarshal([]byte(cr.ChangedFilesJSON), &cr.ChangedFiles)
	}
	if cr.ChangedFiles == nil {
		cr.ChangedFiles = []string{}
	}
}

func (s *Service) HasApprovedCodeReview(tenantID, reqID uint64) bool {
	if s == nil || s.db == nil || reqID == 0 {
		return false
	}
	var cnt int64
	s.db.Model(&model.CodeReviewRequest{}).
		Where("tenant_id = ? AND requirement_id = ? AND status IN ?", tenantID, reqID, []string{"approved", "merged"}).
		Count(&cnt)
	return cnt > 0
}

func (s *Service) CreateOrRefreshCodeReview(tenantID, userID uint64, userName string, reqID uint64) (*model.CodeReviewRequest, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	targetBranch := strings.TrimSpace(proj.DefaultBranch)
	if targetBranch == "" {
		targetBranch = "main"
	}
	sourceBranch := fmt.Sprintf("feat/req-%d", req.ID)
	diffSummary := ""
	diffPreview := ""
	changedFiles := make([]string, 0)

	if diffData, err := s.GetProjectGitDiffForReqUser(tenantID, userID, proj.ID, req.ID, 48*1024); err == nil && diffData != nil {
		if br, ok := diffData["branch"].(string); ok && strings.TrimSpace(br) != "" {
			sourceBranch = strings.TrimSpace(br)
		}
		if st, ok := diffData["diff_stat"].(string); ok {
			diffSummary = strings.TrimSpace(st)
		}
		if df, ok := diffData["diff"].(string); ok {
			if len(df) > 32*1024 {
				df = df[:32*1024] + "\n... (已截断) ..."
			}
			diffPreview = df
		}
		if rawFiles, ok := diffData["files"]; ok {
			b, _ := json.Marshal(rawFiles)
			var fitems []struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(b, &fitems) == nil {
				for _, fi := range fitems {
					if fi.Path != "" {
						changedFiles = append(changedFiles, fi.Path)
					}
				}
			}
		}
	}
	filesJSON, _ := json.Marshal(changedFiles)

	var existing model.CodeReviewRequest
	if s.db.Where("tenant_id = ? AND requirement_id = ? AND status = ?", tenantID, req.ID, "pending").Order("id DESC").First(&existing).Error == nil {
		existing.SourceBranch = sourceBranch
		existing.TargetBranch = targetBranch
		existing.DiffSummary = diffSummary
		existing.DiffPreview = diffPreview
		existing.ChangedFilesJSON = string(filesJSON)
		_ = s.db.Save(&existing).Error
		decodeCodeReview(&existing)
		return &existing, nil
	}

	cr := &model.CodeReviewRequest{
		TenantID:         tenantID,
		ProjectID:        proj.ID,
		RequirementID:    req.ID,
		SourceBranch:     sourceBranch,
		TargetBranch:     targetBranch,
		DiffSummary:      diffSummary,
		DiffPreview:      diffPreview,
		ChangedFilesJSON: string(filesJSON),
		ChangedFiles:     changedFiles,
		Status:           "pending",
		CreatedBy:        userID,
		CreatedByName:    fallbackStr(userName, "系统"),
	}
	if err := s.db.Create(cr).Error; err != nil {
		return nil, err
	}
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     proj.ID,
		Action:        "code_review_created",
		FromStatus:    req.Status,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("已创建代码评审单 #%d（%s -> %s），等待评审通过后合入主干", cr.ID, sourceBranch, targetBranch),
		CreatedBy:     userID,
		CreatedByName: fallbackStr(userName, "代码门禁"),
		CreatedAt:     time.Now(),
	}).Error
	return cr, nil
}

func (s *Service) ApproveCodeReview(tenantID, reviewerID uint64, reviewerName string, reviewID uint64, comment string, push bool) (*model.CodeReviewRequest, map[string]any, error) {
	var cr model.CodeReviewRequest
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reviewID).First(&cr).Error; err != nil {
		return nil, nil, errors.New("代码评审单不存在")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, cr.ProjectID).First(&proj).Error; err != nil {
		return nil, nil, errors.New("关联项目不存在")
	}
	now := time.Now()
	cr.Status = "approved"
	cr.ReviewerID = reviewerID
	cr.ReviewerName = reviewerName
	cr.ReviewComment = strings.TrimSpace(comment)
	cr.ReviewedAt = &now
	_ = s.db.Save(&cr).Error

	// Perform actual merge (+ pre_merge_check_cmd gate inside CommitProjectGit)
	msg := fmt.Sprintf("feat(req-%d): approved by %s", cr.RequirementID, reviewerName)
	mergeRes, err := s.CommitProjectGit(tenantID, reviewerID, reviewerName, proj.ID, cr.RequirementID, msg, push, cr.TargetBranch)
	if err != nil {
		cr.Status = "pending"
		cr.PreMergeCheckOutput = err.Error()
		_ = s.db.Save(&cr).Error
		decodeCodeReview(&cr)
		return &cr, nil, fmt.Errorf("审批已记录，但合入/预检失败：%w", err)
	}
	cr.Status = "merged"
	if outStr, ok := mergeRes["pre_merge_check_output"].(string); ok && outStr != "" {
		cr.PreMergeCheckOutput = outStr
	}
	_ = s.db.Save(&cr).Error
	decodeCodeReview(&cr)
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: cr.RequirementID,
		ProjectID:     cr.ProjectID,
		Action:        "code_review_approved",
		Note:          fmt.Sprintf("%s 审批通过代码评审单 #%d 并完成主干合入（%s -> %s）%s", reviewerName, cr.ID, cr.SourceBranch, cr.TargetBranch, formatOptionalNote(cr.ReviewComment)),
		CreatedBy:     reviewerID,
		CreatedByName: reviewerName,
		CreatedAt:     time.Now(),
	}).Error
	return &cr, mergeRes, nil
}

func (s *Service) RequestChangesCodeReview(tenantID, reviewerID uint64, reviewerName string, reviewID uint64, comment string, triggerAI bool) (*model.CodeReviewRequest, uint64, error) {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return nil, 0, errors.New("打回修改必须填写具体的评审意见")
	}
	var cr model.CodeReviewRequest
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reviewID).First(&cr).Error; err != nil {
		return nil, 0, errors.New("代码评审单不存在")
	}
	now := time.Now()
	cr.Status = "changes_requested"
	cr.ReviewerID = reviewerID
	cr.ReviewerName = reviewerName
	cr.ReviewComment = comment
	cr.ReviewedAt = &now
	_ = s.db.Save(&cr).Error
	decodeCodeReview(&cr)

	// Record review feedback as a requirement supplement so AI sees it cleanly on rework
	_ = s.db.Create(&model.RequirementSupplement{
		TenantID:      tenantID,
		RequirementID: cr.RequirementID,
		ContentMD:     fmt.Sprintf("【Code Review #%d 打回修改意见（评审人：%s）】\n%s", cr.ID, reviewerName, comment),
		CreatedBy:     reviewerID,
		CreatedByName: reviewerName,
		CreatedAt:     now,
	}).Error
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: cr.RequirementID,
		ProjectID:     cr.ProjectID,
		Action:        "code_review_changes_requested",
		Note:          fmt.Sprintf("%s 在代码评审单 #%d 提出修改意见：%s", reviewerName, cr.ID, comment),
		CreatedBy:     reviewerID,
		CreatedByName: reviewerName,
		CreatedAt:     now,
	}).Error

	var runID uint64
	if triggerAI && cr.RequirementID > 0 {
		// Move requirement back to InDev if needed and launch AI workflow to fix
		_ = s.db.Model(&model.Requirement{}).Where("id = ?", cr.RequirementID).Updates(map[string]any{
			"status":            model.ReqStatusInDev,
			"status_changed_at": now,
		}).Error
		if run, _, err := s.StartRun(tenantID, reviewerID, reviewerName, cr.RequirementID, 0, "", 1); err == nil && run != nil {
			runID = run.ID
		}
	}
	return &cr, runID, nil
}

func formatOptionalNote(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return "；评审意见：" + s
}

// ==================== Code Review HTTP Handlers ====================

func (h *Handler) listCodeReviews(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.CodeReviewRequest
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, reqID).Order("id DESC").Find(&items).Error
	for i := range items {
		decodeCodeReview(&items[i])
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createCodeReview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cr, err := h.svc.CreateOrRefreshCodeReview(p.User.TenantID, p.User.ID, p.User.Nickname, reqID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "代码评审", "创建代码评审单", fmt.Sprintf("需求 #%d 发起代码评审 #%d", reqID, cr.ID), "")
	httpx.OK(c, cr)
}

func (h *Handler) approveCodeReview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reviewID, _ := strconv.ParseUint(c.Param("reviewId"), 10, 64)
	var body struct {
		Comment string `json:"comment"`
		Push    bool   `json:"push"`
	}
	_ = c.ShouldBindJSON(&body)
	cr, mergeRes, err := h.svc.ApproveCodeReview(p.User.TenantID, p.User.ID, p.User.Nickname, reviewID, body.Comment, body.Push)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "代码评审", "审批通过并合入主干", fmt.Sprintf("评审单 #%d 通过并合入 %s", cr.ID, cr.TargetBranch), auth.SensitiveConfig)
	httpx.OK(c, gin.H{"review": cr, "merge_result": mergeRes})
}

func (h *Handler) requestChangesCodeReview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reviewID, _ := strconv.ParseUint(c.Param("reviewId"), 10, 64)
	var body struct {
		Comment   string `json:"comment"`
		TriggerAI bool   `json:"trigger_ai"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	cr, runID, err := h.svc.RequestChangesCodeReview(p.User.TenantID, p.User.ID, p.User.Nickname, reviewID, body.Comment, body.TriggerAI)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "代码评审", "打回修改", fmt.Sprintf("评审单 #%d 退回修改（trigger_ai=%v, run=%d）", cr.ID, body.TriggerAI, runID), "")
	httpx.OK(c, gin.H{"review": cr, "triggered_run_id": runID})
}
