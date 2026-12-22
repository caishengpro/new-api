package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// SupplierPortalAuth accepts only credentials issued by the supplier portal:
// a portal JWT from the portal browser session or an sok_ supplier API token.
// Dashboard sessions, dashboard JWTs and personal access tokens are rejected.
func SupplierPortalAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		raw, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || strings.TrimSpace(raw) == "" {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "sok_") {
			authorizeSupplierToken(c, raw)
			return
		}
		identity, err := service.ParseSupplierPortalAccessToken(raw)
		if err != nil {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		user, err := service.ValidateSupplierPortalIdentity(identity)
		if err != nil {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		setSupplierPortalContext(c, user, identity)
		c.Next()
	}
}

func authorizeSupplierToken(c *gin.Context, rawToken string) {
	token, err := model.FindSupplierAPITokenByHash(model.HashSupplierToken(rawToken))
	if err != nil || token == nil || token.Status != model.SupplierTokenStatusActive || (token.ExpiresAt > 0 && token.ExpiresAt < common.GetTimestamp()) {
		abortSupplierAuth(c, http.StatusUnauthorized)
		return
	}
	if !supplierIPAllowed(c, token.AllowIPs) {
		abortSupplierAuth(c, http.StatusForbidden)
		return
	}
	user, err := model.GetUserById(token.OwnerUserId, false)
	if err != nil || user.Status != common.UserStatusEnabled {
		abortSupplierAuth(c, http.StatusUnauthorized)
		return
	}
	common.SetContextKey(c, constant.ContextKeyUserId, token.OwnerUserId)
	c.Set("supplier_token_id", token.Id)
	_ = model.TouchSupplierAPIToken(token.Id, common.GetTimestamp())
	c.Next()
}

func supplierIPAllowed(c *gin.Context, allowIPs string) bool {
	allowIPs = strings.TrimSpace(allowIPs)
	if allowIPs == "" {
		return true
	}
	remoteHost, _, err := net.SplitHostPort(c.ClientIP())
	if err != nil {
		remoteHost = c.ClientIP()
	}
	for entry := range strings.SplitSeq(allowIPs, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == remoteHost {
			return true
		}
		if _, network, err := net.ParseCIDR(entry); err == nil && network.Contains(net.ParseIP(remoteHost)) {
			return true
		}
	}
	return false
}

func abortSupplierAuth(c *gin.Context, status int) {
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatusJSON(status, gin.H{
		"success": false,
		"message": http.StatusText(status),
	})
}

// setSupplierPortalContext exposes the portal user through the same context
// keys the supplier controllers already read, without setting any dashboard
// auth identity or access-token context.
func setSupplierPortalContext(c *gin.Context, user *model.UserBase, identity service.AuthIdentity) {
	c.Set("id", user.Id)
	c.Set("username", user.Username)
	c.Set("role", user.Role)
	c.Set("group", user.Group)
	c.Set("user_group", user.Group)
	c.Set("session_id", identity.SessionID)
	c.Set("auth_version", identity.UserAuthVersion)
	c.Set("session_version", identity.SessionVersion)
	user.WriteContext(c)
}

func SupplierAdminAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := service.SupplierPortalBearer(c.GetHeader("Authorization"))
		if !ok {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		identity, err := service.ParseSupplierPortalAccessToken(raw)
		if err != nil {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		user, err := service.ValidateSupplierPortalIdentity(identity)
		if err != nil {
			abortSupplierAuth(c, http.StatusUnauthorized)
			return
		}
		if user.Role < common.RoleAdminUser {
			abortSupplierAuth(c, http.StatusForbidden)
			return
		}
		setSupplierPortalContext(c, user, identity)
		c.Next()
	}
}
