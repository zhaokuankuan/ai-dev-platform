package auth

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const CookieName = "aidev_token"

type Claims struct {
	UserID   uint64 `json:"uid"`
	TenantID uint64 `json:"tid"`
	Username string `json:"usr"`
	jwt.RegisteredClaims
}

type Principal struct {
	User          model.User      `json:"user"`
	Role          model.Role      `json:"role"`
	GlobalPerms   map[string]bool `json:"-"`
	IsSystemAdmin bool            `json:"is_system_admin"`
}

func (p *Principal) HasGlobalPerm(perm string) bool {
	if p == nil {
		return false
	}
	if p.IsSystemAdmin {
		return true
	}
	return p.GlobalPerms[perm]
}

func (p *Principal) HasAnyGlobalPerm(perms ...string) bool {
	for _, perm := range perms {
		if p.HasGlobalPerm(perm) {
			return true
		}
	}
	return false
}

type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

func (s *Service) IssueToken(user *model.User) (string, error) {
	expHours := s.cfg.Auth.TokenExpireHrs
	if expHours <= 0 {
		expHours = 168
	}
	now := time.Now()
	claims := Claims{
		UserID:   user.ID,
		TenantID: user.TenantID,
		Username: user.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(expHours) * time.Hour)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.cfg.Auth.JWTSecret))
}

func (s *Service) ParseToken(tokenStr string) (*Claims, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(s.cfg.Auth.JWTSecret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := tok.Claims.(*Claims)
	if !ok || !tok.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}

func (s *Service) LoadPrincipal(userID uint64) (*Principal, error) {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return nil, err
	}
	if user.Status != model.UserStatusActive {
		return nil, errors.New("账号已禁用或待审核")
	}
	var role model.Role
	if err := s.db.First(&role, user.RoleID).Error; err != nil {
		return nil, err
	}
	role.Permissions = DecodeStringSlice(role.PermissionsJSON)
	permMap := make(map[string]bool, len(role.Permissions))
	for _, k := range role.Permissions {
		permMap[k] = true
	}
	isAdmin := user.IsSeedAdmin || role.Code == "sys_admin"
	return &Principal{
		User:          user,
		Role:          role,
		GlobalPerms:   permMap,
		IsSystemAdmin: isAdmin,
	}, nil
}

// EffectiveProjectPerms computes dual-layer RBAC permissions inside a project:
// SystemAdmin => all perms; Non-member => empty;
// Member => (ProjectRole perms if set, else GlobalRole perms) UNION ExtraPerms.
func (s *Service) EffectiveProjectPerms(p *Principal, projectID uint64) (map[string]bool, bool, error) {
	if p == nil {
		return nil, false, nil
	}
	if p.IsSystemAdmin {
		all := make(map[string]bool)
		for _, k := range AllPermissionKeys() {
			all[k] = true
		}
		return all, true, nil
	}
	var member model.ProjectMember
	err := s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, projectID, p.User.ID).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return map[string]bool{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}

	perms := make(map[string]bool)
	if member.ProjectRoleID > 0 {
		var prole model.Role
		if err := s.db.First(&prole, member.ProjectRoleID).Error; err == nil {
			for _, k := range DecodeStringSlice(prole.PermissionsJSON) {
				perms[k] = true
			}
		}
	} else {
		for k, v := range p.GlobalPerms {
			if v {
				perms[k] = true
			}
		}
	}
	for _, k := range DecodeStringSlice(member.ExtraPermsJSON) {
		perms[k] = true
	}
	return perms, true, nil
}

func (s *Service) HasProjectPerm(p *Principal, projectID uint64, perm string) bool {
	if p == nil {
		return false
	}
	if p.IsSystemAdmin {
		return true
	}
	perms, isMember, err := s.EffectiveProjectPerms(p, projectID)
	if err != nil || !isMember {
		return false
	}
	return perms[perm]
}

func (s *Service) HasAnyProjectPerm(p *Principal, projectID uint64, want ...string) bool {
	if p == nil {
		return false
	}
	if p.IsSystemAdmin {
		return true
	}
	perms, isMember, err := s.EffectiveProjectPerms(p, projectID)
	if err != nil || !isMember {
		return false
	}
	for _, w := range want {
		if perms[w] {
			return true
		}
	}
	return false
}

// AccessibleProjectIDs returns all project IDs visible to principal.
// Second return value is true when all projects in tenant are visible.
func (s *Service) AccessibleProjectIDs(p *Principal) ([]uint64, bool, error) {
	if p.IsSystemAdmin || p.HasGlobalPerm(PermProjectEditAll) {
		var ids []uint64
		err := s.db.Model(&model.Project{}).Where("tenant_id = ?", p.User.TenantID).Pluck("id", &ids).Error
		return ids, true, err
	}
	var ids []uint64
	err := s.db.Model(&model.ProjectMember{}).
		Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).
		Pluck("project_id", &ids).Error
	return ids, false, err
}

func (s *Service) AuthenticatePassword(username, password string) (*model.User, error) {
	username = strings.TrimSpace(username)
	var user model.User
	if err := s.db.Where("tenant_id = ? AND username = ?", model.DefaultTenantID, username).First(&user).Error; err != nil {
		return nil, errors.New("用户名或密码错误")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, errors.New("用户名或密码错误")
	}
	if user.Status == model.UserStatusDisabled {
		return nil, errors.New("该账号已被禁用，请联系管理员")
	}
	if user.Status == model.UserStatusPending {
		return nil, errors.New("账号正在等待管理员审核")
	}
	now := time.Now()
	_ = s.db.Model(&user).Update("last_login_at", now).Error
	user.LastLoginAt = &now
	return &user, nil
}

func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	return string(b), err
}

func DecodeStringSlice(raw string) []string {
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	return out
}

func EncodeStringSlice(list []string) string {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func DecodeUint64Slice(raw string) []uint64 {
	if raw == "" {
		return []uint64{}
	}
	var out []uint64
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []uint64{}
	}
	return out
}

func EncodeUint64Slice(list []uint64) string {
	if list == nil {
		list = []uint64{}
	}
	b, _ := json.Marshal(list)
	return string(b)
}
