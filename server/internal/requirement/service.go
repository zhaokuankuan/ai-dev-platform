package requirement

import (
	"errors"
	"fmt"
	"math"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

const MaxPrereqsPerRequirement = 10

type Service struct {
	db      *gorm.DB
	authSvc *auth.Service
}

func NewService(db *gorm.DB, authSvc *auth.Service) *Service {
	return &Service{db: db, authSvc: authSvc}
}

// CanReviewRequirement enforces category-scoped reviewers when configured on FeatureCategory.
func (s *Service) CanReviewRequirement(p *auth.Principal, req *model.Requirement) bool {
	if p.IsSystemAdmin {
		return true
	}
	if req.FeatureCategoryID > 0 {
		var fc model.ProjectFeatureCategory
		if err := s.db.First(&fc, req.FeatureCategoryID).Error; err == nil {
			reviewers := auth.DecodeUint64Slice(fc.ReviewerIDsJSON)
			if len(reviewers) > 0 {
				for _, rid := range reviewers {
					if rid == p.User.ID {
						return true
					}
				}
				return false
			}
		}
	}
	return s.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqReview)
}

// GetUnmetPrereqs returns upstream prerequisite requirements whose code is not yet ready
// (status not in Testing / PendingRelease / Completed / Deleted).
func (s *Service) GetUnmetPrereqs(reqID uint64) []model.Requirement {
	var links []model.RequirementPrereq
	if err := s.db.Where("requirement_id = ?", reqID).Find(&links).Error; err != nil || len(links) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(links))
	for _, l := range links {
		ids = append(ids, l.PrereqID)
	}
	var unmet []model.Requirement
	_ = s.db.Select("id, title, status, progress").
		Where("id IN ? AND status NOT IN ?", ids, model.PrereqSatisfiedStatuses()).
		Order("id ASC").
		Find(&unmet).Error
	return unmet
}

// SetPrereqs replaces prerequisite links for reqID with cycle detection (DFS) & max-10 guard.
func (s *Service) SetPrereqs(tenantID, projectID, reqID uint64, prereqIDs []uint64) error {
	seen := map[uint64]bool{}
	cleaned := make([]uint64, 0, len(prereqIDs))
	for _, pid := range prereqIDs {
		if pid == 0 {
			continue
		}
		if pid == reqID {
			return errors.New("前置需求不能包含自身")
		}
		if !seen[pid] {
			seen[pid] = true
			cleaned = append(cleaned, pid)
		}
	}
	if len(cleaned) > MaxPrereqsPerRequirement {
		return fmt.Errorf("前置需求最多设置 %d 条", MaxPrereqsPerRequirement)
	}

	if len(cleaned) > 0 {
		// Verify all prereqs belong to the same project and are not deleted
		var count int64
		s.db.Model(&model.Requirement{}).
			Where("tenant_id = ? AND project_id = ? AND id IN ? AND status != ?", tenantID, projectID, cleaned, model.ReqStatusDeleted).
			Count(&count)
		if int(count) != len(cleaned) {
			return errors.New("前置需求必须是同一项目下未删除的有效需求")
		}

		// Build adjacency list of existing prereqs in this project: req -> its prereqs
		var links []model.RequirementPrereq
		s.db.Joins("JOIN requirements ON requirements.id = requirement_prereqs.requirement_id").
			Where("requirements.tenant_id = ? AND requirements.project_id = ?", tenantID, projectID).
			Find(&links)

		adj := map[uint64][]uint64{}
		for _, l := range links {
			if l.RequirementID == reqID {
				continue // replaced
			}
			adj[l.RequirementID] = append(adj[l.RequirementID], l.PrereqID)
		}
		adj[reqID] = cleaned

		// Check if any candidate prereq can reach reqID (forming a cycle)
		for _, start := range cleaned {
			if hasPath(adj, start, reqID, map[uint64]bool{}) {
				return fmt.Errorf("前置需求 #%d 与当前需求 #%d 形成循环依赖，已拒绝", start, reqID)
			}
		}
	}

	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND requirement_id = ?", tenantID, reqID).Delete(&model.RequirementPrereq{}).Error; err != nil {
			return err
		}
		for _, pid := range cleaned {
			if err := tx.Create(&model.RequirementPrereq{
				TenantID:      tenantID,
				RequirementID: reqID,
				PrereqID:      pid,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func hasPath(adj map[uint64][]uint64, cur, target uint64, visited map[uint64]bool) bool {
	if cur == target {
		return true
	}
	if visited[cur] {
		return false
	}
	visited[cur] = true
	for _, next := range adj[cur] {
		if hasPath(adj, next, target, visited) {
			return true
		}
	}
	return false
}

// TargetStatusAfterDevDone determines whether a 100% completed requirement lands in PendingRelease(7) or Testing(4).
func TargetStatusAfterDevDone(proj *model.Project, category int) int {
	if category == model.ReqCatQuery || category == model.ReqCatSecurityScan || category == model.ReqCatDocGen || category == model.ReqCatFuncAreaJudge || category == model.ReqCatSystemCall {
		return model.ReqStatusTesting
	}
	if proj != nil && proj.EnableReleaseStage {
		return model.ReqStatusPendingRelease
	}
	return model.ReqStatusTesting
}

// InitialSubmittedStatus determines landing status upon creation/submission.
func InitialSubmittedStatus(proj *model.Project, category int) int {
	if category == model.ReqCatQuery || (proj != nil && proj.SkipReview) {
		return model.ReqStatusDevPending
	}
	return model.ReqStatusReviewPending
}

// RecalcRequirementFromModules updates parent BillingPoints, EstimatedDays, and weighted Progress.
// Returns (allModulesDone bool, error).
func (s *Service) RecalcRequirementFromModules(tx *gorm.DB, req *model.Requirement) (bool, error) {
	var mods []model.RequirementModule
	if err := tx.Where("requirement_id = ?", req.ID).Order("sort ASC, id ASC").Find(&mods).Error; err != nil {
		return false, err
	}
	if len(mods) == 0 {
		return false, nil
	}
	var sumPoints, sumDays, weightedSum, weightTotal float64
	allDone := true
	for _, m := range mods {
		sumPoints += m.BillingPoints
		sumDays += m.EstimatedDays
		w := m.BillingPoints
		if w <= 0 {
			w = 1
		}
		weightedSum += float64(m.Progress) * w
		weightTotal += w
		if m.Progress < 100 {
			allDone = false
		}
	}
	progress := 0
	if weightTotal > 0 {
		progress = int(math.Round(weightedSum / weightTotal))
	}
	if allDone {
		progress = 100
	} else if progress >= 100 {
		progress = 99
	}

	req.BillingPoints = math.Round(sumPoints*100) / 100
	req.EstimatedDays = math.Round(sumDays*100) / 100
	req.Progress = progress

	return allDone, tx.Model(req).Updates(map[string]any{
		"billing_points": req.BillingPoints,
		"estimated_days": req.EstimatedDays,
		"progress":       req.Progress,
		"updated_at":     time.Now(),
	}).Error
}

func (s *Service) AppendLog(tx *gorm.DB, req *model.Requirement, action string, fromStatus, toStatus int, note string, p *auth.Principal) error {
	var uid uint64
	uname := "系统自动"
	if p != nil {
		uid = p.User.ID
		uname = p.User.Nickname
	}
	return tx.Create(&model.RequirementLog{
		TenantID:      req.TenantID,
		RequirementID: req.ID,
		ProjectID:     req.ProjectID,
		Action:        action,
		FromStatus:    fromStatus,
		ToStatus:      toStatus,
		Note:          note,
		CreatedBy:     uid,
		CreatedByName: uname,
	}).Error
}
