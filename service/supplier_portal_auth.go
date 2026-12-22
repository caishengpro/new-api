package service

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	SupplierPortalCookieName = "new_api_supplier_refresh"
	supplierPortalAudience   = "new-api-supplier-portal"
	supplierPortalTokenUse   = "supplier_portal_access"
	supplierPortalIssuer     = "new-api"
)

type SupplierPortalAuthBundle struct {
	AccessToken     string           `json:"access_token"`
	TokenType       string           `json:"token_type"`
	AccessExpiresAt int64            `json:"access_expires_at"`
	Session         LoginSessionView `json:"session"`
	RefreshToken    string           `json:"-"`
}

func supplierPortalSigningKey() []byte {
	return authSigningKey("supplier-portal-access")
}

func IssueSupplierPortalAccessToken(identity AuthIdentity) (string, int64, error) {
	if identity.UserID <= 0 || identity.SessionID == "" || identity.UserAuthVersion <= 0 || identity.SessionVersion <= 0 {
		return "", 0, ErrAuthTokenInvalid
	}
	now := time.Now()
	expiresAt := now.Add(AccessTokenTTL)
	claims := authClaims{
		TokenUse:        supplierPortalTokenUse,
		SessionID:       identity.SessionID,
		UserAuthVersion: identity.UserAuthVersion,
		SessionVersion:  identity.SessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    supplierPortalIssuer,
			Subject:   strconv.Itoa(identity.UserID),
			Audience:  jwt.ClaimStrings{supplierPortalAudience},
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			NotBefore: jwt.NewNumericDate(now.Add(-5 * time.Second)),
			IssuedAt:  jwt.NewNumericDate(now),
			ID:        uuid.NewString(),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(supplierPortalSigningKey())
	return signed, expiresAt.Unix(), err
}

func ParseSupplierPortalAccessToken(raw string) (AuthIdentity, error) {
	claims, err := parseAuthClaims(raw, supplierPortalTokenUse, supplierPortalSigningKey())
	if err != nil {
		return AuthIdentity{}, err
	}
	if !slices.Contains(claims.Audience, supplierPortalAudience) || claims.Issuer != supplierPortalIssuer {
		return AuthIdentity{}, ErrAuthTokenInvalid
	}
	userID, err := strconv.Atoi(claims.Subject)
	if err != nil || userID <= 0 || claims.SessionID == "" || claims.UserAuthVersion <= 0 || claims.SessionVersion <= 0 {
		return AuthIdentity{}, ErrAuthTokenInvalid
	}
	return AuthIdentity{
		UserID:          userID,
		SessionID:       claims.SessionID,
		UserAuthVersion: claims.UserAuthVersion,
		SessionVersion:  claims.SessionVersion,
	}, nil
}

// ValidateSupplierPortalIdentity confirms the portal JWT still maps to a live
// session and an enabled account. The dashboard middleware never sees a portal
// JWT: it is signed for a different audience and key purpose.
func ValidateSupplierPortalIdentity(identity AuthIdentity) (*model.UserBase, error) {
	_, user, err := ValidateLoginSession(identity)
	if err != nil {
		return nil, err
	}
	if user.Status != common.UserStatusEnabled {
		return nil, ErrLoginSessionRevoked
	}
	return user, nil
}

func CreateSupplierPortalSession(userID int, loginMethod, ip, userAgent string) (*SupplierPortalAuthBundle, error) {
	bundle, err := CreateLoginSession(userID, loginMethod, ip, userAgent)
	if err != nil {
		return nil, err
	}
	return supplierPortalBundleFromLoginSession(bundle)
}

func SupplierPortalSessionFromVerifiedLogin(bundle *AuthBundle) (*SupplierPortalAuthBundle, error) {
	return supplierPortalBundleFromLoginSession(bundle)
}

func supplierPortalBundleFromLoginSession(bundle *AuthBundle) (*SupplierPortalAuthBundle, error) {
	if bundle == nil || bundle.RefreshToken == "" {
		return nil, ErrAuthTokenInvalid
	}
	identity, err := ParseAccessToken(bundle.AccessToken)
	if err != nil {
		return nil, err
	}
	accessToken, expiresAt, err := IssueSupplierPortalAccessToken(identity)
	if err != nil {
		return nil, err
	}
	return &SupplierPortalAuthBundle{
		AccessToken:     accessToken,
		TokenType:       "Bearer",
		AccessExpiresAt: expiresAt,
		Session:         bundle.Session,
		RefreshToken:    bundle.RefreshToken,
	}, nil
}

func RefreshSupplierPortalSession(rawRefreshToken, expectedSID, ip, userAgent string) (*SupplierPortalAuthBundle, *model.User, error) {
	bundle, user, err := RefreshLoginSession(rawRefreshToken, expectedSID, ip, userAgent)
	if err != nil {
		return nil, nil, err
	}
	portalBundle, err := supplierPortalBundleFromLoginSession(bundle)
	if err != nil {
		return nil, nil, err
	}
	return portalBundle, user, nil
}

func WriteSupplierPortalRefreshCookie(c *gin.Context, rawToken string) {
	expiresAt := time.Now().Add(LoginSessionTTL)
	if sid, _, ok := splitRefreshToken(rawToken); ok {
		if session, err := model.GetUserSessionCached(sid); err == nil && session.ExpiresAt > time.Now().Unix() {
			expiresAt = time.Unix(session.ExpiresAt, 0)
		}
	}
	maxAge := max(int(time.Until(expiresAt)/time.Second), 1)
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     SupplierPortalCookieName,
		Value:    rawToken,
		Path:     "/api/supplier-portal/auth",
		MaxAge:   maxAge,
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func ClearSupplierPortalRefreshCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     SupplierPortalCookieName,
		Value:    "",
		Path:     "/api/supplier-portal/auth",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func SupplierPortalBearer(header string) (string, bool) {
	raw, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	return raw, raw != ""
}
