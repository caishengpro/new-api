package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/codex2api/auth"
	"github.com/codex2api/cache"
	"github.com/codex2api/database"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func newTeamTestHarness(t *testing.T) (*gin.Engine, *database.DB, *Handler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := database.New("sqlite", filepath.Join(t.TempDir(), "team.db"))
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })

	settings, err := db.GetSystemSettings(context.Background())
	must(t, err)
	tc := cache.NewMemory(4)
	store := auth.NewStore(db, tc, settings)
	h := NewHandler(store, db, tc, nil, "root-test-secret")
	r := gin.New()
	h.RegisterRoutes(r)
	return r, db, h
}

type teamClient struct {
	t       *testing.T
	r       *gin.Engine
	cookies map[string]*http.Cookie
}

func (c *teamClient) do(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	c.t.Helper()
	var cookies []*http.Cookie
	for _, cookie := range c.cookies {
		cookies = append(cookies, cookie)
	}
	rec := teamTestRequest(c.t, c.r, method, path, body, headers, cookies...)
	for _, cookie := range rec.Result().Cookies() {
		if _, ok := c.cookies[cookie.Name]; ok {
			if cookie.Value == "" || cookie.MaxAge < 0 {
				delete(c.cookies, cookie.Name)
			} else {
				c.cookies[cookie.Name] = cookie
			}
		}
	}
	return rec
}

func teamTestRequest(t *testing.T, r *gin.Engine, method, path string, body any, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		must(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestTeamIsolationEndToEnd(t *testing.T) {
	r, db, _ := newTeamTestHarness(t)
	ctx := context.Background()
	rootHeaders := map[string]string{"X-Admin-Key": "root-test-secret"}

	// Root 创建两个子管理账号。
	for _, name := range []string{"agent-a", "agent-b"} {
		rec := teamTestRequest(t, r, http.MethodPost, "/api/admin/teams", map[string]any{
			"username": name, "password": "long-secure-password-123", "display_name": name,
			"permissions": []string{"accounts", "proxies", "keys", "usage"},
		}, rootHeaders)
		equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}

	// 验证 Root 会话 Cookie 不会意外授予子管理权限。
	rec := teamTestRequest(t, r, http.MethodGet, "/api/admin/health", nil, rootHeaders)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// 子管理 A/B 登录并拿到 HttpOnly Cookie。
	clientA := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	clientB := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	login := func(username string, client *teamClient) {
		rec := teamTestRequest(t, r, http.MethodPost, "/api/team/login", map[string]string{
			"username": username, "password": "long-secure-password-123",
		}, nil)
		if rec.Code != http.StatusOK {
			m, _ := db.GetTeamMemberByUsername(context.Background(), username)
			t.Fatalf("login %s failed: status=%d body=%s member=%+v bcrypt=%v", username, rec.Code, rec.Body.String(), m, bcrypt.CompareHashAndPassword([]byte(m.PasswordHash), []byte("long-secure-password-123")))
		}
		var resp map[string]any
		must(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		equal(t, "member", resp["role"])
		cookies := rec.Result().Cookies()
		notEmpty(t, cookies)
		for _, cookie := range cookies {
			assertTrue(t, cookie.HttpOnly)
			client.cookies[cookie.Name] = cookie
		}
	}
	login("agent-a", clientA)
	login("agent-b", clientB)

	// 子管理不能管理其他子管理或访问全局设置。
	rec = clientA.do(http.MethodGet, "/api/admin/teams", nil, nil)
	equal(t, http.StatusForbidden, rec.Code, fmt.Sprintf("teams: %s", rec.Body.String()))
	assertTrue(t, strings.Contains(rec.Body.String(), "无权访问此功能"), rec.Body.String())
	rec = clientA.do(http.MethodGet, "/api/admin/settings", nil, nil)
	equal(t, http.StatusForbidden, rec.Code, fmt.Sprintf("settings: %s", rec.Body.String()))

	// A 创建账号与 API Key；B 创建的账号与 Key 互不可见。
	rec = clientA.do(http.MethodPost, "/api/admin/accounts", map[string]any{
		"name": "a-account", "refresh_token": "rt-team-a-unique",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var createdA struct {
		CreatedIDs []int64 `json:"created_ids"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &createdA))
	length(t, createdA.CreatedIDs, 1)
	accountA := createdA.CreatedIDs[0]

	rec = clientB.do(http.MethodPost, "/api/admin/accounts", map[string]any{
		"name": "b-account", "refresh_token": "rt-team-b-unique",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var createdB struct {
		CreatedIDs []int64 `json:"created_ids"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &createdB))
	length(t, createdB.CreatedIDs, 1)
	accountB := createdB.CreatedIDs[0]

	rec = clientA.do(http.MethodGet, "/api/admin/accounts", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var listA struct {
		Accounts []struct {
			ID int64 `json:"id"`
		} `json:"accounts"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &listA))
	length(t, listA.Accounts, 1)
	equal(t, accountA, listA.Accounts[0].ID)

	// 跨租户操作一律 404，不泄露资源存在性。
	rec = clientA.do(http.MethodGet, "/api/admin/accounts/"+itoa(accountB), nil, nil)
	equal(t, http.StatusNotFound, rec.Code)
	rec = clientA.do(http.MethodDelete, "/api/admin/accounts/"+itoa(accountB), nil, nil)
	equal(t, http.StatusNotFound, rec.Code)

	// 导出端点返回明文 refresh_token，绝不能被子管理命中；集合型读接口也不能
	// 通过 ids 参数读到他人账号（否则可用号池凭据横向提权）。
	for _, path := range []string{
		"/api/admin/accounts/export",
		"/api/admin/accounts/grok/export",
		"/api/admin/accounts/claude/export",
		"/api/admin/accounts/antigravity/export",
		"/api/admin/accounts/recycle-bin/export",
		"/api/admin/accounts/export?ids=" + itoa(accountB),
	} {
		rec = clientA.do(http.MethodGet, path, nil, nil)
		equal(t, http.StatusForbidden, rec.Code, path+" "+rec.Body.String())
	}
	for _, tc := range []struct{ path, field string }{
		{"/api/admin/accounts/live", "accounts"},
		{"/api/admin/accounts/page-stats", "stats"},
	} {
		path := tc.path + "?ids=" + itoa(accountA) + "," + itoa(accountB)
		rec = clientA.do(http.MethodGet, path, nil, nil)
		equal(t, http.StatusOK, rec.Code, path+" "+rec.Body.String())
		var payload map[string]json.RawMessage
		must(t, json.Unmarshal(rec.Body.Bytes(), &payload))
		var scoped map[string]json.RawMessage
		must(t, json.Unmarshal(payload[tc.field], &scoped))
		_, hasA := scoped[itoa(accountA)]
		_, hasB := scoped[itoa(accountB)]
		assertTrue(t, hasA, path+" missing own account: "+rec.Body.String())
		assertTrue(t, !hasB, path+" leaked account B: "+rec.Body.String())
	}

	rec = clientA.do(http.MethodPost, "/api/admin/keys", map[string]any{
		"name": "a-key",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var keyA struct {
		ID int64 `json:"id"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &keyA))
	notZero(t, keyA.ID)

	rec = clientA.do(http.MethodGet, "/api/admin/usage/logs", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Root 禁用 A：A 的会话必须立即失效。
	rec = clientA.do(http.MethodGet, "/api/team/me", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	membersRes := teamTestRequest(t, r, http.MethodGet, "/api/admin/teams", nil, rootHeaders)
	equal(t, http.StatusOK, membersRes.Code)
	var members struct {
		Members []struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"members"`
	}
	must(t, json.Unmarshal(membersRes.Body.Bytes(), &members))
	var memberAID int64
	for _, m := range members.Members {
		if m.Username == "agent-a" {
			memberAID = m.ID
		}
	}
	notZero(t, memberAID)
	rec = teamTestRequest(t, r, http.MethodPatch, "/api/admin/teams/"+itoa(memberAID), map[string]any{"enabled": false}, rootHeaders)
	equal(t, http.StatusOK, rec.Code)
	rec = clientA.do(http.MethodGet, "/api/admin/health", nil, nil)
	equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())

	// 删除子管理后其资产回归 Root，且 B 仍不可见。
	rec = teamTestRequest(t, r, http.MethodDelete, "/api/admin/teams/"+itoa(memberAID), nil, rootHeaders)
	equal(t, http.StatusOK, rec.Code)
	owner, err := db.GetAssetTeamMemberID(ctx, "accounts", accountA)
	must(t, err)
	assertFalse(t, owner.Valid)
	rec = clientB.do(http.MethodGet, "/api/admin/accounts", nil, nil)
	equal(t, http.StatusOK, rec.Code)
	var listB struct {
		Accounts []struct {
			ID int64 `json:"id"`
		} `json:"accounts"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &listB))
	length(t, listB.Accounts, 1)
	equal(t, accountB, listB.Accounts[0].ID)
}

// 账号 ID 与子管理 ID 属于两套独立自增序列，创建时可能恰好相等而掩盖错绑。
// 这里先让两套序列错开，再确认新账号归属的是登录者本人，不是某个同号 ID。
func TestTeamAccountOwnershipIgnoresIDCollision(t *testing.T) {
	r, db, _ := newTeamTestHarness(t)
	ctx := context.Background()
	rootHeaders := map[string]string{"X-Admin-Key": "root-test-secret"}

	// 先建账号与子管理，把两个序列都推高，随后它们的下一个 ID 才可能重合。
	rec := teamTestRequest(t, r, http.MethodPost, "/api/admin/accounts", map[string]any{
		"name": "root-account", "refresh_token": "rt-root-seed-unique",
	}, rootHeaders)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, name := range []string{"owner-a", "owner-b", "owner-c"} {
		rec = teamTestRequest(t, r, http.MethodPost, "/api/admin/teams", map[string]any{
			"username": name, "password": "long-secure-password-123",
			"permissions": []string{"accounts"},
		}, rootHeaders)
		equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}

	member, err := db.GetTeamMemberByUsername(ctx, "owner-c")
	must(t, err)
	client := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	rec = teamTestRequest(t, r, http.MethodPost, "/api/team/login", map[string]string{
		"username": "owner-c", "password": "long-secure-password-123",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		client.cookies[cookie.Name] = cookie
	}

	rec = client.do(http.MethodPost, "/api/admin/accounts", map[string]any{
		"name": "owned-account", "refresh_token": "rt-owned-by-c-unique",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var created struct {
		CreatedIDs []int64 `json:"created_ids"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &created))
	length(t, created.CreatedIDs, 1)

	owner, err := db.GetAssetTeamMemberID(ctx, "accounts", created.CreatedIDs[0])
	must(t, err)
	assertTrue(t, owner.Valid, "新账号必须属于创建者")
	equal(t, member.ID, owner.Int64)

	// 错绑会让别的供应商看到并管理这个账号，列表必须只对自己可见。
	rec = client.do(http.MethodGet, "/api/admin/accounts", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var list struct {
		Accounts []struct {
			ID int64 `json:"id"`
		} `json:"accounts"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &list))
	length(t, list.Accounts, 1)
	equal(t, created.CreatedIDs[0], list.Accounts[0].ID)
}

func TestTeamEmptyListResponses(t *testing.T) {
	r, _, _ := newTeamTestHarness(t)
	rootHeaders := map[string]string{"X-Admin-Key": "root-test-secret"}

	// 空集合仍须返回合法 JSON 对象，前端页面不能因空 body 渲染失败。
	for _, path := range []string{"/api/admin/proxies", "/api/admin/keys", "/api/admin/keys?view=lite"} {
		rec := teamTestRequest(t, r, http.MethodGet, path, nil, rootHeaders)
		equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body map[string]json.RawMessage
		must(t, json.Unmarshal(rec.Body.Bytes(), &body), path)
		assertTrue(t, len(body) > 0, path)
	}

	// 子管理无资产时同样返回空集合 JSON，而不是空 body。
	rec := teamTestRequest(t, r, http.MethodPost, "/api/admin/teams", map[string]any{
		"username": "empty-agent", "password": "long-secure-password-123",
		"permissions": []string{"accounts", "proxies", "keys", "usage"},
	}, rootHeaders)
	equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	client := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	rec = teamTestRequest(t, r, http.MethodPost, "/api/team/login", map[string]string{
		"username": "empty-agent", "password": "long-secure-password-123",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		client.cookies[cookie.Name] = cookie
	}
	for _, path := range []string{"/api/admin/proxies", "/api/admin/keys", "/api/admin/accounts"} {
		rec = client.do(http.MethodGet, path, nil, nil)
		equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body map[string]json.RawMessage
		must(t, json.Unmarshal(rec.Body.Bytes(), &body), path)
		assertTrue(t, len(body) > 0, path)
	}

	// 账号分页列表的 facets 必须是空数组而不是 null：
	// 前端对 facets.tags / email_domains 直接 map，null 会让整页渲染崩溃。
	rec = client.do(http.MethodGet, "/api/admin/accounts?view=page&page=1&page_size=20&channel=codex", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var paged struct {
		Facets struct {
			Tags         []string `json:"tags"`
			EmailDomains []any    `json:"email_domains"`
		} `json:"facets"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &paged), rec.Body.String())
	assertFalse(t, paged.Facets.Tags == nil, "facets.tags must be an empty array, got null")
	assertFalse(t, paged.Facets.EmailDomains == nil, "facets.email_domains must be an empty array, got null")
}

func must(t *testing.T, err error, extra ...any) {
	t.Helper()
	if err != nil {
		t.Fatal(append([]any{err}, extra...)...)
	}
}

func equal(t *testing.T, got, want any, extra ...any) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v (%v)", got, want, extra)
	}
}

func length(t *testing.T, got any, want int, extra ...any) {
	t.Helper()
	n := reflect.ValueOf(got).Len()
	if n != want {
		t.Fatalf("len = %d, want %d (%v)", n, want, extra)
	}
}

func notEmpty(t *testing.T, got any) {
	t.Helper()
	v, ok := got.([]*http.Cookie)
	if !ok || len(v) == 0 {
		t.Fatalf("expected non-empty cookies, got %#v", got)
	}
}

func assertTrue(t *testing.T, cond bool, msg ...any) {
	t.Helper()
	if !cond {
		t.Fatal(msg...)
	}
}

func assertFalse(t *testing.T, cond bool, msg ...any) {
	t.Helper()
	if cond {
		t.Fatal(msg...)
	}
}

func notZero(t *testing.T, got int64) {
	t.Helper()
	if got == 0 {
		t.Fatal("expected non-zero id")
	}
}

func TestTeamPermissionDelegationAndEnforcement(t *testing.T) {
	r, db, _ := newTeamTestHarness(t)
	ctx := context.Background()
	rootHeaders := map[string]string{"X-Admin-Key": "root-test-secret"}

	// Root 创建一个只能使用账号、并允许继续创建下级子代理的管理员。
	rec := teamTestRequest(t, r, http.MethodPost, "/api/admin/teams", map[string]any{
		"username":    "lead-agent",
		"password":    "long-secure-password-123",
		"permissions": []string{"accounts", "sub_admins"},
	}, rootHeaders)
	equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var leadResp struct {
		Member teamMemberView `json:"member"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &leadResp))
	equal(t, strings.Join(leadResp.Member.Permissions, ","), "accounts,sub_admins")

	client := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	rec = teamTestRequest(t, r, http.MethodPost, "/api/team/login", map[string]string{
		"username": "lead-agent", "password": "long-secure-password-123",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		client.cookies[cookie.Name] = cookie
	}

	// 未授权能力一律 403：代理与 API Key 均被阻断。
	for _, path := range []string{"/api/admin/proxies", "/api/admin/keys"} {
		rec = client.do(http.MethodGet, path, nil, nil)
		equal(t, http.StatusForbidden, rec.Code, path+" "+rec.Body.String())
	}
	rec = client.do(http.MethodGet, "/api/admin/accounts", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// 允许创建下级，但授予超出自身权限集合必须 403。
	rec = client.do(http.MethodPost, "/api/admin/teams", map[string]any{
		"username":    "child-agent",
		"password":    "long-secure-password-123",
		"permissions": []string{"accounts", "keys"},
	}, nil)
	equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	rec = client.do(http.MethodPost, "/api/admin/teams", map[string]any{
		"username":    "child-agent",
		"password":    "long-secure-password-123",
		"permissions": []string{"accounts"},
	}, nil)
	equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var childResp struct {
		Member teamMemberView `json:"member"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &childResp))
	childDB, err := db.GetTeamMemberByUsername(ctx, "child-agent")
	must(t, err)
	assertTrue(t, childDB.ParentID.Valid, fmt.Sprintf("%+v", childDB))
	equal(t, leadResp.Member.ID, childDB.ParentID.Int64)
	assertTrue(t, childResp.Member.ParentID != nil, rec.Body.String())
	equal(t, leadResp.Member.ID, *childResp.Member.ParentID)
	equal(t, strings.Join(childResp.Member.Permissions, ","), "accounts")

	// Root 创建同级账号；下级管理员既看不到也不能改同级账号。
	rec = teamTestRequest(t, r, http.MethodPost, "/api/admin/teams", map[string]any{
		"username":    "sibling-agent",
		"password":    "long-secure-password-123",
		"permissions": []string{"accounts"},
	}, rootHeaders)
	equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var siblingResp struct {
		Member teamMemberView `json:"member"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &siblingResp))

	rec = client.do(http.MethodGet, "/api/admin/teams", nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var visible struct {
		Members []teamMemberView `json:"members"`
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &visible))
	length(t, visible.Members, 2)
	rec = client.do(http.MethodPatch, "/api/admin/teams/"+itoa(siblingResp.Member.ID), map[string]any{"enabled": false}, nil)
	equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	// 下级一旦申请 sub_admins 即被自身权限上限拦截。
	rec = client.do(http.MethodPatch, "/api/admin/teams/"+itoa(childResp.Member.ID), map[string]any{
		"permissions": []string{"accounts", "sub_admins"},
	}, nil)
	equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	// 删除下级管理员时，其会话立即失效。
	childClient := &teamClient{t: t, r: r, cookies: map[string]*http.Cookie{}}
	rec = teamTestRequest(t, r, http.MethodPost, "/api/team/login", map[string]string{
		"username": "child-agent", "password": "long-secure-password-123",
	}, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		childClient.cookies[cookie.Name] = cookie
	}
	rec = client.do(http.MethodDelete, "/api/admin/teams/"+itoa(childResp.Member.ID), nil, nil)
	equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = childClient.do(http.MethodGet, "/api/team/me", nil, nil)
	equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())

	// 滑动续期不得更换令牌：管理页并发请求携带同一个 Cookie，
	// 一旦轮换，其余并发请求会 401 并把子管理踢回主管理员登录页。
	var sessionValue string
	for name, cookie := range client.cookies {
		if strings.HasPrefix(name, "codex_team_session") {
			sessionValue = cookie.Value
		}
	}
	assertTrue(t, sessionValue != "", "expected a team session cookie")
	for range 3 {
		rec = client.do(http.MethodGet, "/api/team/me", nil, nil)
		equal(t, http.StatusOK, rec.Code, rec.Body.String())
		rec = client.do(http.MethodGet, "/api/admin/accounts", nil, nil)
		equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, cookie := range rec.Result().Cookies() {
			if strings.HasPrefix(cookie.Name, "codex_team_session") {
				equal(t, cookie.Value, sessionValue, "session token must not rotate on every request")
			}
		}
	}
}
