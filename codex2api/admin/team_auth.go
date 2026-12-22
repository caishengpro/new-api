package admin

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/codex2api/database"
	"github.com/codex2api/internal/i18n"
	"github.com/codex2api/security"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

const (
	teamRoleKey         = "codex_team_role"
	teamMemberIDKey     = "codex_team_member_id"
	teamMemberNameKey   = "codex_team_member_name"
	teamPermissionsKey  = "codex_team_permissions"
	teamParentIDKey     = "codex_team_parent_id"
	teamSessionCookie   = "__Host-codex_team_session"
	teamSessionFallback = "codex_team_session"
	teamBcryptCost      = 12
	teamMinPasswordLen  = 12
	teamMaxPasswordLen  = 128
	teamMinUsernameLen  = 3
	teamMaxUsernameLen  = 32
)

var teamUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

type teamAuthThrottle struct {
	inner *adminAuthThrottle
}

func newTeamAuthThrottle() *teamAuthThrottle {
	return &teamAuthThrottle{inner: newAdminAuthThrottle()}
}

func (t *teamAuthThrottle) throttleKey(ip, username string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(username))))
	return ip + "|" + hex.EncodeToString(sum[:8])
}

func (t *teamAuthThrottle) retryAfter(ip, username string, now time.Time) time.Duration {
	if t == nil || t.inner == nil {
		return 0
	}
	return max(t.inner.retryAfter(ip, now), t.inner.retryAfter(t.throttleKey(ip, username), now))
}

func (t *teamAuthThrottle) recordFailure(ip, username string, now time.Time) time.Duration {
	if t == nil || t.inner == nil {
		return 0
	}
	a := t.inner.recordFailure(ip, now)
	b := t.inner.recordFailure(t.throttleKey(ip, username), now)
	return max(a, b)
}

func (t *teamAuthThrottle) reset(ip, username string) {
	if t == nil || t.inner == nil {
		return
	}
	t.inner.reset(ip)
	t.inner.reset(t.throttleKey(ip, username))
}

type teamMemberView struct {
	ID            int64    `json:"id"`
	Username      string   `json:"username"`
	DisplayName   string   `json:"display_name"`
	Enabled       bool     `json:"enabled"`
	Permissions   []string `json:"permissions"`
	ParentID      *int64   `json:"parent_id,omitempty"`
	AccountCount  int64    `json:"account_count"`
	ProxyCount    int64    `json:"proxy_count"`
	KeyCount      int64    `json:"key_count"`
	TotalRequests int64    `json:"total_requests"`
	TotalTokens   int64    `json:"total_tokens"`
	CreatedAt     string   `json:"created_at"`
}

var teamPermissionNames = []struct {
	bit  database.TeamPermission
	name string
}{
	{database.TeamPermManageAccounts, "accounts"},
	{database.TeamPermManageProxies, "proxies"},
	{database.TeamPermManageKeys, "keys"},
	{database.TeamPermViewUsage, "usage"},
	{database.TeamPermManageSubAdmins, "sub_admins"},
}

func teamPermissionList(perms database.TeamPermission) []string {
	result := make([]string, 0, len(teamPermissionNames))
	for _, item := range teamPermissionNames {
		if perms&item.bit != 0 {
			result = append(result, item.name)
		}
	}
	return result
}

func parseTeamPermissions(names []string) (database.TeamPermission, error) {
	var perms database.TeamPermission
	for _, name := range names {
		found := false
		for _, item := range teamPermissionNames {
			if item.name == name {
				perms |= item.bit
				found = true
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("未知权限: %s", name)
		}
	}
	return perms, nil
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	id := v.Int64
	return &id
}

func teamMemberFromSummary(s database.TeamUsageSummary) teamMemberView {
	return teamMemberView{
		ID:            s.MemberID,
		Username:      s.Username,
		DisplayName:   s.DisplayName,
		Enabled:       s.Enabled,
		Permissions:   teamPermissionList(s.Permissions),
		ParentID:      nullInt64Ptr(s.ParentID),
		AccountCount:  s.AccountCount,
		ProxyCount:    s.ProxyCount,
		KeyCount:      s.KeyCount,
		TotalRequests: s.TotalRequests,
		TotalTokens:   s.TotalTokens,
		CreatedAt:     s.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func teamSessionCookieSecure(c *gin.Context) bool {
	if strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		return true
	}
	if c.Request.TLS != nil {
		return true
	}
	host := c.Request.Host
	if host == "" {
		return false
	}
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	// 浏览器把 localhost / 127.0.0.1 / ::1 视作可信来源，允许携带 Secure 的
	// __Host- Cookie；若不给 Secure，浏览器会直接丢弃 __Host- 前缀 Cookie，
	// 导致登录接口返回 200 但后续会话全部 401。
	return strings.EqualFold(hostname, "localhost") ||
		hostname == "127.0.0.1" || hostname == "::1" || hostname == "[::1]"
}

func teamSessionCookieName(secure bool) string {
	if secure {
		return teamSessionCookie
	}
	return teamSessionFallback
}

func (h *Handler) issueTeamSessionCookie(c *gin.Context, token string) {
	// 非 HTTPS 一律使用非 __Host- 的普通 Cookie：__Host- 要求 Secure，
	// 在 http:// 下浏览器会直接丢弃，导致登录成功但后续会话全 401。
	// 仅 HTTPS（TLS 或可信反向代理声明 X-Forwarded-Proto: https）才使用 __Host-。
	secure := teamSessionCookieSecure(c)
	secure = secure && (c.Request.TLS != nil ||
		strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https"))
	name := teamSessionCookieName(secure)
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   8 * 60 * 60,
	})
}

func (h *Handler) clearTeamSessionCookies(c *gin.Context) {
	secure := teamSessionCookieSecure(c)
	for _, name := range []string{teamSessionCookie, teamSessionFallback} {
		http.SetCookie(c.Writer, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}
}

func (h *Handler) readTeamSessionToken(c *gin.Context) string {
	if cookie, err := c.Cookie(teamSessionCookie); err == nil && cookie != "" {
		return cookie
	}
	if cookie, err := c.Cookie(teamSessionFallback); err == nil && cookie != "" {
		return cookie
	}
	return ""
}

// teamRoleFromContext 返回 "root"、"member" 或空（未认证）。
func teamRoleFromContext(c *gin.Context) string {
	v, _ := c.Get(teamRoleKey)
	role, _ := v.(string)
	return role
}

func teamAuthFailure(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": i18n.ForRequest(c.Request, message)})
}

// registerTeamAuthRoutes 注册无需 admin 密钥的子管理会话端点。
func (h *Handler) registerTeamAuthRoutes(r *gin.Engine) {
	team := r.Group("/api/team")
	team.POST("/login", h.TeamLogin)
	team.POST("/logout", h.TeamLogout)
	team.GET("/me", h.TeamMe)
}

// TeamLogin 校验子管理用户名与密码，成功后下发 HttpOnly 会话 Cookie。
// 统一失败响应并对 IP/账号组合限流，防止用户名枚举与暴力破解。
func (h *Handler) TeamLogin(c *gin.Context) {
	clientIP := c.ClientIP()
	var probe struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	_ = c.ShouldBindJSON(&probe)
	username := strings.ToLower(strings.TrimSpace(probe.Username))
	if retry := h.teamAuthThrottle.retryAfter(clientIP, username, time.Now()); retry > 0 {
		c.Header("Retry-After", strconv.Itoa(int((retry+time.Second-1)/time.Second)))
		teamAuthFailure(c, http.StatusTooManyRequests, "登录失败次数过多，请稍后再试")
		return
	}

	// ShouldBindJSON 只能消费一次请求体；这里直接用已解析的 probe，
	// 避免第二次绑定失败将所有合法登录判为 401。
	password := probe.Password
	if len(password) > teamMaxPasswordLen {
		teamAuthFailure(c, http.StatusUnauthorized, "用户名或密码错误")
		h.teamAuthThrottle.recordFailure(clientIP, username, time.Now())
		return
	}

	ctx := c.Request.Context()
	member, err := h.db.GetTeamMemberByUsername(ctx, username)
	// 即使用户名不存在也走一次 bcrypt 比较，抹平响应时间差异。
	hash := dummyBcryptHash
	enabled := false
	if member != nil {
		hash = member.PasswordHash
		enabled = member.Enabled
	}
	passwordOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	if err != nil || member == nil || !enabled || !passwordOK {
		security.SecurityAuditLog("TEAM_LOGIN_FAILED", "ip="+security.SanitizeLog(clientIP))
		if blocked := h.teamAuthThrottle.recordFailure(clientIP, username, time.Now()); blocked > 0 {
			c.Header("Retry-After", strconv.Itoa(int((blocked+time.Second-1)/time.Second)))
			teamAuthFailure(c, http.StatusTooManyRequests, "登录失败次数过多，请稍后再试")
			return
		}
		teamAuthFailure(c, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

	token, err := h.db.CreateTeamSession(ctx, member.ID)
	if err != nil {
		teamAuthFailure(c, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}
	h.teamAuthThrottle.reset(clientIP, username)
	h.issueTeamSessionCookie(c, token)
	c.JSON(http.StatusOK, gin.H{
		"role":         "member",
		"member_id":    member.ID,
		"username":     member.Username,
		"display_name": member.DisplayName,
		"permissions":  teamPermissionList(member.Permissions),
		"parent_id":    nullInt64Ptr(member.ParentID),
	})
}

// TeamLogout 在服务端删除会话并清除 Cookie。
func (h *Handler) TeamLogout(c *gin.Context) {
	if token := h.readTeamSessionToken(c); token != "" {
		_ = h.db.DeleteTeamSession(c.Request.Context(), token)
	}
	h.clearTeamSessionCookies(c)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// TeamMe 返回当前子管理身份；未登录或会话已失效返回 401。
func (h *Handler) TeamMe(c *gin.Context) {
	if token := h.readTeamSessionToken(c); token != "" {
		member, newToken, err := h.db.GetTeamSessionMember(c.Request.Context(), token)
		if err != nil {
			teamAuthFailure(c, http.StatusInternalServerError, "会话校验失败")
			return
		}
		if member == nil || !member.Enabled {
			h.clearTeamSessionCookies(c)
			teamAuthFailure(c, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		if newToken != "" {
			h.issueTeamSessionCookie(c, newToken)
		}
		c.Set(teamMemberIDKey, member.ID)
		c.Set(teamMemberNameKey, member.Username)
		c.Set(teamRoleKey, "member")
		c.Set(teamPermissionsKey, member.Permissions)
		c.Set(teamParentIDKey, member.ParentID)
	}
	memberID, ok := c.Get(teamMemberIDKey)
	if !ok || teamRoleFromContext(c) != "member" {
		teamAuthFailure(c, http.StatusUnauthorized, "未登录或会话已过期")
		return
	}
	name, _ := c.Get(teamMemberNameKey)
	permVal, _ := c.Get(teamPermissionsKey)
	perms, _ := permVal.(database.TeamPermission)
	parentVal, _ := c.Get(teamParentIDKey)
	parentID, _ := parentVal.(sql.NullInt64)
	c.JSON(http.StatusOK, gin.H{
		"role":         "member",
		"member_id":    memberID,
		"username":     name,
		"display_name": name,
		"permissions":  teamPermissionList(perms),
		"parent_id":    nullInt64Ptr(parentID),
	})
}

func validateTeamUsername(username string) error {
	if len(username) < teamMinUsernameLen || len(username) > teamMaxUsernameLen || !teamUsernamePattern.MatchString(username) {
		return errors.New("用户名需为 3-32 位字母、数字、点、下划线或短横线，且以字母或数字开头")
	}
	return nil
}

func validateTeamPassword(password string) error {
	if len(password) < teamMinPasswordLen || len(password) > teamMaxPasswordLen {
		return errors.New("密码长度需在 12-128 位之间")
	}
	return nil
}

func hashTeamPassword(password string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), teamBcryptCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

// dummyBcryptHash 对应固定占位口令，用于抹平不存在用户名的比较耗时。
var dummyBcryptHash = func() string {
	h, err := bcrypt.GenerateFromPassword([]byte("codex2api-nonexistent-team-member-placeholder"), teamBcryptCost)
	if err != nil {
		panic(err)
	}
	return string(h)
}()
