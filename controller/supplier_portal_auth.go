package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type supplierPortalLoginRequest struct {
	Username          string `json:"username"`
	Password          string `json:"password"`
	PasswordEncrypted string `json:"password_encrypted"`
	EncryptionKeyID   string `json:"encryption_key_id"`
}

type supplierPortalVerifyRequest struct {
	FlowToken string `json:"flow_token"`
	Code      string `json:"code"`
}

// SupplierPortalLogin authenticates against the existing user store with the
// same password verifier as the dashboard, but issues a separate portal JWT
// and refresh cookie. A dashboard session is neither accepted nor modified.
func SupplierPortalLogin(c *gin.Context) {
	setAuthNoStore(c)
	var req supplierPortalLoginRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		writeSupplierPortalAuthError(c, http.StatusBadRequest, "AUTH_INVALID_PARAMETERS")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	password := req.Password
	if common.PasswordLoginEncryptionEnabled {
		if req.PasswordEncrypted == "" || req.EncryptionKeyID == "" {
			writeSupplierPortalAuthError(c, http.StatusBadRequest, "AUTH_INVALID_PARAMETERS")
			return
		}
		decrypted, err := common.DecryptPassword(req.PasswordEncrypted, req.EncryptionKeyID)
		if err != nil {
			writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
			return
		}
		password = decrypted
	}
	if req.Username == "" || password == "" {
		writeSupplierPortalAuthError(c, http.StatusBadRequest, "AUTH_INVALID_PARAMETERS")
		return
	}
	user := model.User{Username: req.Username, Password: password}
	if err := user.ValidateAndFill(); err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	challenge, err := service.StartLoginVerification(&user, "supplier_portal", nil)
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusForbidden, "AUTH_VERIFICATION_REQUIRED")
		return
	}
	if challenge != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": challenge})
		return
	}
	bundle, err := service.CreateSupplierPortalSession(user.Id, "supplier_portal", c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	currentUser, err := model.GetSelfUserById(user.Id)
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	writeSupplierPortalLoginResponse(c, currentUser, bundle)
}

func SupplierPortalVerifyLogin(c *gin.Context) {
	setAuthNoStore(c)
	var request supplierPortalVerifyRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || request.FlowToken == "" {
		writeSupplierPortalAuthError(c, http.StatusBadRequest, "AUTH_INVALID_PARAMETERS")
		return
	}
	if request.Code == "" {
		writeSupplierPortalAuthError(c, http.StatusBadRequest, "AUTH_INVALID_PARAMETERS")
		return
	}
	bundle, _, err := service.VerifyLoginCode(request.FlowToken, request.Code, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	portalBundle, err := service.SupplierPortalSessionFromVerifiedLogin(bundle)
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	user, err := model.GetSelfUserById(portalIdentityUserID(portalBundle))
	if err != nil {
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
		return
	}
	writeSupplierPortalLoginResponse(c, user, portalBundle)
}

func portalIdentityUserID(bundle *service.SupplierPortalAuthBundle) int {
	identity, err := service.ParseSupplierPortalAccessToken(bundle.AccessToken)
	if err != nil {
		return 0
	}
	return identity.UserID
}

func SupplierPortalRefresh(c *gin.Context) {
	setAuthNoStore(c)
	rawRefreshToken, err := c.Cookie(service.SupplierPortalCookieName)
	if err != nil || rawRefreshToken == "" {
		service.ClearSupplierPortalRefreshCookie(c)
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_REFRESH")
		return
	}
	bundle, user, err := service.RefreshSupplierPortalSession(
		rawRefreshToken,
		c.GetHeader("X-Supplier-Session"),
		c.ClientIP(),
		c.Request.UserAgent(),
	)
	if err != nil {
		if errors.Is(err, service.ErrRefreshTokenInvalid) || errors.Is(err, service.ErrLoginSessionRevoked) || errors.Is(err, service.ErrLoginSessionMismatch) {
			service.ClearSupplierPortalRefreshCookie(c)
		}
		writeSupplierPortalAuthError(c, http.StatusUnauthorized, "AUTH_INVALID_REFRESH")
		return
	}
	service.WriteSupplierPortalRefreshCookie(c, bundle.RefreshToken)
	writeSupplierPortalLoginResponse(c, user, bundle)
}

func SupplierPortalLogout(c *gin.Context) {
	setAuthNoStore(c)
	expectedSID := strings.TrimSpace(c.GetHeader("X-Supplier-Session"))
	rawRefreshToken, cookieErr := c.Cookie(service.SupplierPortalCookieName)
	cookieSID, hasCookieSID := service.RefreshTokenSID(rawRefreshToken)
	if expectedSID != "" && cookieErr == nil && hasCookieSID && cookieSID != expectedSID {
		writeSupplierPortalAuthError(c, http.StatusForbidden, "AUTH_SESSION_MISMATCH")
		return
	}
	if rawAccessToken, ok := service.SupplierPortalBearer(c.GetHeader("Authorization")); ok {
		if identity, err := service.ParseSupplierPortalAccessToken(rawAccessToken); err == nil {
			if expectedSID != "" && expectedSID != identity.SessionID {
				writeSupplierPortalAuthError(c, http.StatusForbidden, "AUTH_SESSION_MISMATCH")
				return
			}
			if _, err := model.RevokeUserSession(identity.UserID, identity.SessionID, "supplier_portal_logout"); err != nil {
				writeSupplierPortalAuthError(c, http.StatusInternalServerError, "AUTH_INTERNAL_ERROR")
				return
			}
			if cookieErr == nil && hasCookieSID && cookieSID == identity.SessionID {
				_ = service.RevokeByRefreshToken(rawRefreshToken, identity.SessionID, "supplier_portal_logout")
			}
			service.ClearSupplierPortalRefreshCookie(c)
			c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
			return
		}
	}
	if rawRefreshToken != "" {
		if err := service.RevokeByRefreshToken(rawRefreshToken, expectedSID, "supplier_portal_logout"); err != nil {
			writeSupplierPortalAuthError(c, http.StatusInternalServerError, "AUTH_INTERNAL_ERROR")
			return
		}
	}
	service.ClearSupplierPortalRefreshCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func writeSupplierPortalLoginResponse(c *gin.Context, user *model.User, bundle *service.SupplierPortalAuthBundle) {
	service.WriteSupplierPortalRefreshCookie(c, bundle.RefreshToken)
	model.UpdateUserLastLoginAt(user.Id)
	model.RecordLoginLog(user.Id, user.Role, user.Username, "Logged in successfully via supplier_portal", c.ClientIP(), "login", map[string]any{"method": "supplier_portal"}, model.AuditOther{LoginMethod: "supplier_portal", UserAgent: c.Request.UserAgent()}, c)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"access_token":      bundle.AccessToken,
			"token_type":        bundle.TokenType,
			"access_expires_at": bundle.AccessExpiresAt,
			"session":           bundle.Session,
			"user": gin.H{
				"id":           user.Id,
				"username":     user.Username,
				"display_name": user.DisplayName,
				"role":         user.Role,
				"status":       user.Status,
				"group":        user.Group,
			},
		},
	})
}

func writeSupplierPortalAuthError(c *gin.Context, status int, code string) {
	c.JSON(status, gin.H{"success": false, "code": code, "message": http.StatusText(status)})
}
