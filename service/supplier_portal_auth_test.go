package service

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSupplierPortalAccessTokenIsolatedFromDashboardTokens(t *testing.T) {
	useTestSessionSecret(t)
	identity := AuthIdentity{UserID: 42, SessionID: "portal-session", UserAuthVersion: 3, SessionVersion: 2}

	portalToken, expiresAt, err := IssueSupplierPortalAccessToken(identity)
	require.NoError(t, err)
	assert.Positive(t, expiresAt)

	parsed, err := ParseSupplierPortalAccessToken(portalToken)
	require.NoError(t, err)
	assert.Equal(t, identity, parsed)

	dashboardToken, _, err := IssueAccessToken(identity)
	require.NoError(t, err)
	_, err = ParseSupplierPortalAccessToken(dashboardToken)
	assert.ErrorIs(t, err, ErrAuthTokenInvalid)

	_, err = ParseAccessToken(portalToken)
	assert.ErrorIs(t, err, ErrAuthTokenInvalid)
}

func TestSupplierPortalRefreshCookieIsScopedToAuthRoutes(t *testing.T) {
	previousSecure := common.SessionCookieSecure
	defer func() { common.SessionCookieSecure = previousSecure }()
	common.SessionCookieSecure = false

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	WriteSupplierPortalRefreshCookie(c, "session.secret")

	cookies := recorder.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, SupplierPortalCookieName, cookies[0].Name)
	assert.Equal(t, "/api/supplier-portal/auth", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.Equal(t, http.SameSiteStrictMode, cookies[0].SameSite)
	assert.NotEmpty(t, cookies[0].Value)
}

func TestSupplierPortalBearerRejectsMissingOrBlankCredentials(t *testing.T) {
	_, ok := SupplierPortalBearer("")
	assert.False(t, ok)
	_, ok = SupplierPortalBearer("Bearer    ")
	assert.False(t, ok)
	_, ok = SupplierPortalBearer("Basic token")
	assert.False(t, ok)

	token, ok := SupplierPortalBearer("Bearer  token ")
	assert.True(t, ok)
	assert.Equal(t, "token", token)
}

func TestSupplierPortalIdentityRejectsDisabledUser(t *testing.T) {
	setupAuthSessionTestDB(t)
	user := model.User{Username: "portal-user", Password: "password123", Role: common.RoleCommonUser, Status: common.UserStatusDisabled, AffCode: "portal-aff"}
	require.NoError(t, model.DB.Create(&user).Error)
	session := model.UserSession{
		SID: "disabled-session", UserID: user.Id, Status: model.UserSessionStatusActive,
		UserAuthVersion: user.AuthVersion, Version: 1,
		ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}
	require.NoError(t, model.DB.Create(&session).Error)
	identity := AuthIdentity{UserID: user.Id, SessionID: session.SID, UserAuthVersion: user.AuthVersion, SessionVersion: session.Version}
	_, err := ValidateSupplierPortalIdentity(identity)
	assert.True(t, errors.Is(err, ErrLoginSessionRevoked) || errors.Is(err, ErrAuthTokenInvalid))
}
