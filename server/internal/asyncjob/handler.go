package asyncjob

import (
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db  *gorm.DB
	mgr *Manager
}

func NewHandler(db *gorm.DB, mgr *Manager) *Handler {
	return &Handler{db: db, mgr: mgr}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	api.GET("/jobs", h.list)
	api.GET("/jobs/:jobId", h.detail)
	api.DELETE("/jobs/:jobId", h.remove)
}

func (h *Handler) list(c *gin.Context) {
	p := auth.MustPrincipal(c)
	// Strictly isolate background jobs & notifications by operator (created_by = current user).
	// Only an explicit admin audit query (?scope=all) may list tenant-wide jobs.
	scopeAll := p.IsSystemAdmin && strings.EqualFold(strings.TrimSpace(c.Query("scope")), "all")
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	if !scopeAll {
		q = q.Where("created_by = ?", p.User.ID)
	}
	if pidStr := strings.TrimSpace(c.Query("project_id")); pidStr != "" {
		if pid, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pid > 0 {
			q = q.Where("project_id = ?", pid)
		}
	}
	if kind := strings.TrimSpace(c.Query("kind")); kind != "" {
		parts := strings.Split(kind, ",")
		if len(parts) > 1 {
			q = q.Where("kind IN ?", parts)
		} else {
			q = q.Where("kind = ?", kind)
		}
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		q = q.Where("status = ?", st)
	}
	limit := 20
	if lStr := strings.TrimSpace(c.Query("limit")); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 && l <= 100 {
			limit = l
		}
	}
	var items []model.AsyncJob
	_ = q.Order("id DESC").Limit(limit).Find(&items).Error

	includeResult := c.Query("include_result") == "1"
	var runningCount int64
	rcQ := h.db.Model(&model.AsyncJob{}).Where("tenant_id = ? AND status = ?", p.User.TenantID, StatusRunning)
	if !scopeAll {
		rcQ = rcQ.Where("created_by = ?", p.User.ID)
	}
	_ = rcQ.Count(&runningCount).Error

	for i := range items {
		if includeResult {
			DecodeResult(&items[i])
		}
	}
	httpx.OK(c, gin.H{"items": items, "running_count": runningCount})
}

func (h *Handler) detail(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("jobId"), 10, 64)
	var job model.AsyncJob
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&job).Error; err != nil {
		httpx.NotFound(c, "后台任务不存在")
		return
	}
	if job.CreatedBy != p.User.ID && !p.IsSystemAdmin {
		httpx.Forbidden(c, "无权查看他人发起的后台任务")
		return
	}
	DecodeResult(&job)
	httpx.OK(c, job)
}

func (h *Handler) remove(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("jobId"), 10, 64)
	q := h.db.Where("tenant_id = ? AND id = ? AND status != ?", p.User.TenantID, id, StatusRunning)
	if !p.IsSystemAdmin {
		q = q.Where("created_by = ?", p.User.ID)
	}
	_ = q.Delete(&model.AsyncJob{}).Error
	httpx.OK(c, gin.H{"ok": true})
}
