package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// SupplierPortalAuth accepts either a browser dashboard credential or a
// supplier API token. The dashboard credential is what the self-service page
// sends; sok_ tokens are for suppliers' own OpenAPI clients.
func SupplierPortalAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if ok && strings.HasPrefix(strings.TrimSpace(raw), "sok_") {
			SupplierAuth()(c)
			return
		}
		UserAuth()(c)
	}
}

func SupplierAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		raw, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || strings.TrimSpace(raw) == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		raw = strings.TrimSpace(raw)
		token, err := model.FindSupplierAPITokenByHash(model.HashSupplierToken(raw))
		if err != nil || token == nil {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if token.Status != model.SupplierTokenStatusActive || (token.ExpiresAt > 0 && token.ExpiresAt < common.GetTimestamp()) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if !supplierIPAllowed(c, token.AllowIPs) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		user, err := model.GetUserById(token.OwnerUserId, false)
		if err != nil || user.Status != common.UserStatusEnabled {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		common.SetContextKey(c, constant.ContextKeyUserId, token.OwnerUserId)
		c.Set("supplier_token_id", token.Id)
		_ = model.TouchSupplierAPIToken(token.Id, common.GetTimestamp())
		c.Next()
	}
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
	for _, entry := range strings.Split(allowIPs, ",") {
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
