package auth

import (
	"strings"

	"ai-dev-platform/server/internal/httpx"
	"github.com/gin-gonic/gin"
)

const ctxPrincipalKey = "principal"

func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractToken(c)
		if token == "" {
			httpx.Unauthorized(c, "登录状态已失效，请重新登录")
			c.Abort()
			return
		}
		claims, err := s.ParseToken(token)
		if err != nil {
			httpx.Unauthorized(c, "登录凭据无效或已过期，请重新登录")
			c.Abort()
			return
		}
		principal, err := s.LoadPrincipal(claims.UserID)
		if err != nil {
			httpx.Unauthorized(c, err.Error())
			c.Abort()
			return
		}
		c.Set(ctxPrincipalKey, principal)
		c.Next()
	}
}

func MustPrincipal(c *gin.Context) *Principal {
	v, ok := c.Get(ctxPrincipalKey)
	if !ok {
		return nil
	}
	p, _ := v.(*Principal)
	return p
}

func RequireGlobalPerm(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := MustPrincipal(c)
		if p == nil {
			httpx.Unauthorized(c, "未登录")
			c.Abort()
			return
		}
		if !p.HasAnyGlobalPerm(perms...) {
			httpx.Forbidden(c, "无权限执行该操作")
			c.Abort()
			return
		}
		c.Next()
	}
}

func extractToken(c *gin.Context) string {
	if authz := c.GetHeader("Authorization"); authz != "" {
		if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			return strings.TrimSpace(authz[7:])
		}
	}
	if ck, err := c.Cookie(CookieName); err == nil && ck != "" {
		return ck
	}
	if q := strings.TrimSpace(c.Query("token")); q != "" {
		return q
	}
	return ""
}
