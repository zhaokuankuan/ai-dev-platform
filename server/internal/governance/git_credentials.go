package governance

import (
	"fmt"
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/secretbox"
	"github.com/gin-gonic/gin"
)

func (h *Handler) registerGitCredentialRoutes(api, gov *gin.RouterGroup) {
	// Authenticated users with project access can list credential metadata (masked only, never plaintext) for project binding.
	api.GET("/git-credentials", h.listGitCredentials)
	gov.POST("/git-credentials", h.createGitCredential)
	gov.PUT("/git-credentials/:id", h.updateGitCredential)
	gov.DELETE("/git-credentials/:id", h.deleteGitCredential)
}

func (h *Handler) listGitCredentials(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.GitCredential
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("id DESC").Find(&items).Error
	for i := range items {
		if plain, err := secretbox.DecryptAESGCM(h.secretKey, items[i].SecretEnc); err == nil {
			items[i].SecretMask = secretbox.MaskSecret(items[i].AuthType, plain)
		} else {
			items[i].SecretMask = "**** (已加密)"
		}
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createGitCredential(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name        string `json:"name"`
		AuthType    string `json:"auth_type"`
		HostPattern string `json:"host_pattern"`
		Username    string `json:"username"`
		Secret      string `json:"secret"`
		Remark      string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Secret) == "" {
		httpx.BadRequest(c, "凭据名称与令牌/私钥内容不能为空")
		return
	}
	authType := strings.TrimSpace(req.AuthType)
	if authType != "ssh_key" {
		authType = "pat_https"
	}
	enc, err := secretbox.EncryptAESGCM(h.secretKey, req.Secret)
	if err != nil {
		httpx.InternalError(c, "加密 Git 凭据失败")
		return
	}
	cred := model.GitCredential{
		TenantID:    p.User.TenantID,
		Name:        strings.TrimSpace(req.Name),
		AuthType:    authType,
		HostPattern: strings.TrimSpace(req.HostPattern),
		Username:    strings.TrimSpace(req.Username),
		SecretEnc:   enc,
		Remark:      strings.TrimSpace(req.Remark),
		CreatedBy:   p.User.ID,
	}
	if err := h.db.Create(&cred).Error; err != nil {
		httpx.InternalError(c, "保存 Git 凭据失败")
		return
	}
	cred.SecretMask = secretbox.MaskSecret(cred.AuthType, req.Secret)
	h.audit.Record(c, "governance", "git_cred_create", fmt.Sprintf("新增私有 Git 凭据「%s」(%s)", cred.Name, cred.AuthType), auth.SensitiveConfig)
	httpx.OK(c, cred)
}

func (h *Handler) updateGitCredential(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var cred model.GitCredential
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&cred).Error; err != nil {
		httpx.NotFound(c, "Git 凭据不存在")
		return
	}
	var req struct {
		Name        *string `json:"name"`
		AuthType    *string `json:"auth_type"`
		HostPattern *string `json:"host_pattern"`
		Username    *string `json:"username"`
		Secret      *string `json:"secret"`
		Remark      *string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		cred.Name = strings.TrimSpace(*req.Name)
	}
	if req.AuthType != nil && (*req.AuthType == "pat_https" || *req.AuthType == "ssh_key") {
		cred.AuthType = *req.AuthType
	}
	if req.HostPattern != nil {
		cred.HostPattern = strings.TrimSpace(*req.HostPattern)
	}
	if req.Username != nil {
		cred.Username = strings.TrimSpace(*req.Username)
	}
	if req.Secret != nil && strings.TrimSpace(*req.Secret) != "" {
		enc, err := secretbox.EncryptAESGCM(h.secretKey, *req.Secret)
		if err != nil {
			httpx.InternalError(c, "加密 Git 凭据失败")
			return
		}
		cred.SecretEnc = enc
	}
	if req.Remark != nil {
		cred.Remark = strings.TrimSpace(*req.Remark)
	}
	_ = h.db.Save(&cred).Error
	if plain, err := secretbox.DecryptAESGCM(h.secretKey, cred.SecretEnc); err == nil {
		cred.SecretMask = secretbox.MaskSecret(cred.AuthType, plain)
	}
	h.audit.Record(c, "governance", "git_cred_update", fmt.Sprintf("更新私有 Git 凭据「%s」(#%d)", cred.Name, cred.ID), auth.SensitiveConfig)
	httpx.OK(c, cred)
}

func (h *Handler) deleteGitCredential(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).Delete(&model.GitCredential{}).Error
	// Clear references on projects/repos cleanly
	_ = h.db.Model(&model.Project{}).Where("tenant_id = ? AND git_credential_id = ?", p.User.TenantID, id).Update("git_credential_id", 0).Error
	_ = h.db.Model(&model.ProjectRepo{}).Where("tenant_id = ? AND git_credential_id = ?", p.User.TenantID, id).Update("git_credential_id", 0).Error
	h.audit.Record(c, "governance", "git_cred_delete", fmt.Sprintf("删除私有 Git 凭据 #%d", id), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true})
}
