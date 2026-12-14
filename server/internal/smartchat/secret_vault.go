package smartchat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

var (
	reLabeledSecret = regexp.MustCompile(`(?i)((?:密码|口令|密钥|password|passwd|pwd|api[_-]?key|access[_-]?token|secret[_-]?key)\s*[:=：]\s*)([^\s"'` + "`" + `，,;；\)\]}]{6,128})`)
	reKnownAPIKey   = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{20,128}|ghp_[A-Za-z0-9]{20,80}|glpat-[A-Za-z0-9_-]{18,80})\b`)
	reDSNSecret     = regexp.MustCompile(`(?i)((?:mysql|postgres|postgresql|mongodb|redis|amqp)://[^:\s/]+:)([^@\s]{4,128})(@)`)
)

// RedactAndVaultSecrets scans a SmartChat message for plaintext credentials/API keys,
// stores each extracted secret safely in NodeEnvVar (scoped to the project), and replaces
// the plaintext value in the chat text with {{ENV:KEY_NAME}}.
func RedactAndVaultSecrets(db *gorm.DB, tenantID, userID, projectID uint64, text string) (string, []string) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	vaulted := make([]string, 0)
	seenVal := map[string]string{}

	storeSecret := func(prefix, rawVal string) string {
		val := strings.TrimSpace(rawVal)
		if val == "" || strings.HasPrefix(val, "{{ENV:") || strings.Contains(val, "***") {
			return rawVal
		}
		if existingKey, ok := seenVal[val]; ok {
			return "{{ENV:" + existingKey + "}}"
		}
		sum := sha256.Sum256([]byte(val))
		suffix := strings.ToUpper(hex.EncodeToString(sum[:3]))
		keyName := fmt.Sprintf("CHAT_%s_%s", prefix, suffix)
		seenVal[val] = keyName

		if db != nil {
			var existing model.NodeEnvVar
			err := db.Where("tenant_id = ? AND project_id = ? AND name = ?", tenantID, projectID, keyName).First(&existing).Error
			if err == nil {
				existing.Value = val
				existing.UpdatedBy = userID
				existing.UpdatedAt = time.Now()
				_ = db.Save(&existing).Error
			} else {
				_ = db.Create(&model.NodeEnvVar{
					TenantID:    tenantID,
					ProjectID:   projectID,
					Name:        keyName,
					Value:       val,
					Description: "智能会话自动剥离脱敏凭据（原明文已安全入库）",
					NodeScope:   0,
					UpdatedBy:   userID,
					UpdatedAt:   time.Now(),
				}).Error
			}
		}
		vaulted = append(vaulted, keyName)
		return "{{ENV:" + keyName + "}}"
	}

	out := reDSNSecret.ReplaceAllStringFunc(text, func(m string) string {
		sub := reDSNSecret.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		return sub[1] + storeSecret("DSN_PASS", sub[2]) + sub[3]
	})

	out = reLabeledSecret.ReplaceAllStringFunc(out, func(m string) string {
		sub := reLabeledSecret.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		return sub[1] + storeSecret("SECRET", sub[2])
	})

	out = reKnownAPIKey.ReplaceAllStringFunc(out, func(m string) string {
		return storeSecret("APIKEY", m)
	})

	return out, vaulted
}
