package auth

import (
	"time"

	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	SensitiveAuth   = "auth"
	SensitiveRole   = "role_permission"
	SensitiveUser   = "user_admin"
	SensitiveDelete = "destructive"
	SensitiveConfig = "system_config"
)

type AuditLogger struct {
	db *gorm.DB
}

func NewAuditLogger(db *gorm.DB) *AuditLogger {
	return &AuditLogger{db: db}
}

func (a *AuditLogger) Record(c *gin.Context, module, action, content, sensitive string) {
	var uid uint64
	var uname string
	tenantID := model.DefaultTenantID
	if p := MustPrincipal(c); p != nil {
		uid = p.User.ID
		uname = p.User.Nickname
		tenantID = p.User.TenantID
	}
	ip := ""
	if c != nil {
		ip = c.ClientIP()
	}
	_ = a.db.Create(&model.OperationLog{
		TenantID:          tenantID,
		Module:            module,
		Action:            action,
		Content:           content,
		SensitiveCategory: sensitive,
		OperatorID:        uid,
		OperatorName:      uname,
		ClientIP:          ip,
		CreatedAt:         time.Now(),
	}).Error
}

func (a *AuditLogger) RecordAs(tenantID, uid uint64, uname, ip, module, action, content, sensitive string) {
	_ = a.db.Create(&model.OperationLog{
		TenantID:          tenantID,
		Module:            module,
		Action:            action,
		Content:           content,
		SensitiveCategory: sensitive,
		OperatorID:        uid,
		OperatorName:      uname,
		ClientIP:          ip,
		CreatedAt:         time.Now(),
	}).Error
}
