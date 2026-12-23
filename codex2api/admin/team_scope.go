package admin

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/codex2api/database"
	"github.com/codex2api/internal/i18n"
	"github.com/codex2api/security"
	"github.com/gin-gonic/gin"
)

// teamScopeMiddleware 对子管理会话执行 fail-closed 路由白名单。
// Root（ADMIN_SECRET）不受限；任何未列入白名单的 /api/admin/* 路径对子管理返回 403。
func (h *Handler) teamScopeMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if teamRoleFromContext(c) != "member" {
			c.Next()
			return
		}

		method := c.Request.Method
		path := strings.TrimPrefix(c.FullPath(), "/api/admin")
		if path == "" {
			path = strings.TrimPrefix(c.Request.URL.Path, "/api/admin")
		}
		// FullPath 是路由模板（/accounts/:id），白名单按真实形态书写，
		// 所以先把参数段归一化成数字占位再匹配；未注册路径保持原样。
		path = normalizeTeamRoutePath(path)

		allowed := false
		for _, rule := range teamAllowedRoutes {
			if rule.method == method && rule.pattern.MatchString(path) {
				if rule.permission != 0 && teamPermissions(c)&rule.permission == 0 {
					security.SecurityAuditLog("TEAM_PERMISSION_DENIED", "path="+security.SanitizeLog(path)+" method="+method)
					teamAuthFailure(c, http.StatusForbidden, "当前子管理账号无权访问此功能")
					c.Abort()
					return
				}
				allowed = true
				break
			}
		}
		if !allowed {
			security.SecurityAuditLog("TEAM_SCOPE_DENIED", "path="+security.SanitizeLog(path)+" method="+method)
			teamAuthFailure(c, http.StatusForbidden, "当前子管理账号无权访问此功能")
			c.Abort()
			return
		}

		// 动态 :id 资源必须校验归属，杜绝横向越权。
		if idStr := c.Param("id"); idStr != "" {
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil || id <= 0 {
				teamAuthFailure(c, http.StatusBadRequest, "无效的资源 ID")
				c.Abort()
				return
			}
			table := teamRouteAssetTable(path)
			if table != "" && h.teamOwnershipError(c, table, id) {
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// normalizeTeamRoutePath 把路由模板里的参数段（:id、*rest）替换为数字占位，
// 使白名单能同时表达「只放行数字 ID 的资源路由」和「拒绝同名集合端点」
// （例如 /accounts/:id 放行，而 /accounts/export 不放行）。
func normalizeTeamRoutePath(path string) string {
	if !strings.Contains(path, ":") && !strings.Contains(path, "*") {
		return path
	}
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
			segments[i] = "0"
		}
	}
	return strings.Join(segments, "/")
}

// teamRouteAssetTable 从已放行的路由路径识别 :id 所属资产表。
// 注意 /usage/api-keys/:id/... 用的是复数段名，单独匹配，否则该路由的 :id 不会被校验归属。
func teamRouteAssetTable(path string) string {
	if strings.Contains(path, "/api-keys/") {
		return "api_keys"
	}
	if strings.Contains(path, "/accounts/") {
		return "accounts"
	}
	if strings.Contains(path, "/keys/") {
		return "api_keys"
	}
	return ""
}

type teamRouteRule struct {
	method     string
	pattern    *regexp.Regexp
	permission database.TeamPermission
}

var teamAllowedRoutes = []teamRouteRule{
	// 概览与账号
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/(stats|health)$`), permission: 0},
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/(accounts|accounts/[0-9]+|accounts/page-stats|accounts/live|accounts/analysis)$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/accounts/[0-9]+/(channel-monitor|openai-responses/balance|usage|reset-credits|wham-daily-usage|invite/eligibility|invite/tracking|scheduled-tests|antigravity/state|grok/state)$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodPost, pattern: regexp.MustCompile(`^/(accounts|accounts/at|accounts/import|accounts/folder/import|accounts/codex/batch-models|accounts/codex/agent-identity|accounts/codex/agent-identity/import|accounts/openai-responses|accounts/openai-responses/models|accounts/grok|accounts/grok/import|accounts/grok/oauth/device/start|accounts/grok/oauth/device/poll|accounts/grok/oauth/exchange-code|accounts/antigravity|accounts/antigravity/import|accounts/claude/import|accounts/claude/import-tokens|accounts/claude/import-setup-tokens|accounts/claude/oauth/auth-url|accounts/claude/oauth/exchange-code|accounts/claude/oauth/exchange-session-key)$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodPost, pattern: regexp.MustCompile(`^/accounts/[0-9]+/(enable|lock|reset-status|refresh|usage/refresh|subscription/refresh|antigravity/refresh|antigravity/quota|antigravity/sync|grok/sync|oauth/exchange-code|models/sync-upstream|reset-credits)$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodPatch, pattern: regexp.MustCompile(`^/accounts/[0-9]+(/(openai-responses|note|models|credit|model-cooldown-policy|antigravity|grok))?$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodPut, pattern: regexp.MustCompile(`^/accounts/[0-9]+/channel-monitor$`), permission: database.TeamPermManageAccounts},
	{method: http.MethodDelete, pattern: regexp.MustCompile(`^/accounts/[0-9]+$`), permission: database.TeamPermManageAccounts},

	// 代理池查看与账号代理绑定
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/proxies$`), permission: database.TeamPermManageProxies},
	{method: http.MethodPut, pattern: regexp.MustCompile(`^/accounts/[0-9]+/proxy$`), permission: database.TeamPermManageProxies},

	// API Key 与自身用量统计
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/(keys|keys/[0-9]+)$`), permission: database.TeamPermManageKeys},
	{method: http.MethodPost, pattern: regexp.MustCompile(`^/keys$`), permission: database.TeamPermManageKeys},
	{method: http.MethodPatch, pattern: regexp.MustCompile(`^/keys/[0-9]+$`), permission: database.TeamPermManageKeys},
	{method: http.MethodDelete, pattern: regexp.MustCompile(`^/keys/[0-9]+$`), permission: database.TeamPermManageKeys},
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/usage/(stats|api-keys|api-keys/[0-9]+/accounts|logs|logs/error-summary|chart-data|logs/cleanup-preview)$`), permission: database.TeamPermViewUsage},

	// 子管理自身会话信息
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/team/me$`), permission: 0},

	// 允许再创建下级子代理时开放的团队管理端点
	{method: http.MethodGet, pattern: regexp.MustCompile(`^/teams$`), permission: database.TeamPermManageSubAdmins},
	{method: http.MethodPost, pattern: regexp.MustCompile(`^/teams$`), permission: database.TeamPermManageSubAdmins},
	{method: http.MethodPatch, pattern: regexp.MustCompile(`^/teams/[0-9]+$`), permission: database.TeamPermManageSubAdmins},
	{method: http.MethodDelete, pattern: regexp.MustCompile(`^/teams/[0-9]+$`), permission: database.TeamPermManageSubAdmins},
}

// teamPermissions 返回当前子管理的权限位；非子管理返回全部权限。
func teamPermissions(c *gin.Context) database.TeamPermission {
	if teamRoleFromContext(c) != "member" {
		return database.TeamPermAll
	}
	v, _ := c.Get(teamPermissionsKey)
	perms, _ := v.(database.TeamPermission)
	return perms
}

// teamMemberID 返回当前子管理 ID；非子管理返回 0。
func teamMemberID(c *gin.Context) int64 {
	if teamRoleFromContext(c) != "member" {
		return 0
	}
	v, _ := c.Get(teamMemberIDKey)
	id, _ := v.(int64)
	return id
}

// teamOwnershipError 校验资产归属，不属于当前子管理或不存在时统一返回 404，避免资产枚举。
func (h *Handler) teamOwnershipError(c *gin.Context, table string, id int64) bool {
	memberID := teamMemberID(c)
	if memberID == 0 {
		return false
	}
	owner, err := h.db.GetAssetTeamMemberID(c.Request.Context(), table, id)
	if err != nil {
		teamAuthFailure(c, http.StatusNotFound, "资源不存在")
		return true
	}
	if !owner.Valid || owner.Int64 != memberID {
		security.SecurityAuditLog("TEAM_CROSS_TENANT_DENIED", "table="+table+" id="+strconv.FormatInt(id, 10))
		teamAuthFailure(c, http.StatusNotFound, "资源不存在")
		return true
	}
	return false
}

// teamFilterAccountIDs 把调用方自带的账号 id 收敛到当前子管理的可见范围。
// 集合型读接口（live / page-stats / health-bars 等）直接信任 ids 参数会造成跨租户读取，
// 所以一律先过这里；Root 不受限。
func (h *Handler) teamFilterAccountIDs(c *gin.Context, ids []int64) ([]int64, bool) {
	memberID := teamMemberID(c)
	if memberID == 0 || len(ids) == 0 {
		return ids, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.AccountIDs))
	for _, id := range scope.AccountIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := allowed[id]; ok {
			filtered = append(filtered, id)
		}
	}
	return filtered, true
}

// teamFilterSnapshot 返回只含当前子管理名下账号的快照副本。汇总与 facets 会被重建，
// 调用方必须把它当成一次性视图，不能写回共享缓存。
func (h *Handler) teamFilterSnapshot(c *gin.Context, snapshot *accountListSnapshot) (*accountListSnapshot, bool) {
	if snapshot == nil {
		return nil, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), teamMemberID(c))
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.AccountIDs))
	for _, id := range scope.AccountIDs {
		allowed[id] = struct{}{}
	}
	items := make([]*accountListSnapshotItem, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		if item == nil {
			continue
		}
		if _, ok := allowed[item.ID]; ok {
			items = append(items, item)
		}
	}
	clone := *snapshot
	clone.Items = items
	return &clone, true
}

// teamFilterAccounts 在响应写出前按归属过滤账号列表。
func (h *Handler) teamFilterAccounts(c *gin.Context, accounts []accountResponse) ([]accountResponse, bool) {
	memberID := teamMemberID(c)
	if memberID == 0 {
		return accounts, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.AccountIDs))
	for _, id := range scope.AccountIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]accountResponse, 0, len(accounts))
	for _, acc := range accounts {
		if _, ok := allowed[acc.ID]; ok {
			filtered = append(filtered, acc)
		}
	}
	return filtered, true
}

// teamFilterAccountsPage 在分页/快照响应写出前按归属过滤账号行。
func (h *Handler) teamFilterAccountsPage(c *gin.Context, selection *accountPageSelection) (*accountPageSelection, bool) {
	memberID := teamMemberID(c)
	if memberID == 0 || selection == nil {
		return selection, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.AccountIDs))
	for _, id := range scope.AccountIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]*database.AccountRow, 0, len(selection.Rows))
	for _, row := range selection.Rows {
		if _, ok := allowed[row.ID]; ok {
			filtered = append(filtered, row)
		}
	}
	clone := *selection
	clone.Rows = filtered
	clone.Total = len(filtered)
	clone.Page = 1
	clone.Summary = accountListSummary{}
	// 必须是空切片而不是零值：nil 切片会序列化成 null，
	// 前端对 facets.tags / email_domains 直接 map 会抛错整页崩溃。
	clone.Facets = accountListFacets{Tags: []string{}, EmailDomains: []accountListDomainFacet{}}
	return &clone, true
}

func (h *Handler) teamFilterAPIKeys(c *gin.Context, keys []*database.APIKeyRow) ([]*database.APIKeyRow, bool) {
	memberID := teamMemberID(c)
	if memberID == 0 {
		return keys, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.KeyIDs))
	for _, id := range scope.KeyIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]*database.APIKeyRow, 0, len(keys))
	for _, k := range keys {
		if _, ok := allowed[k.ID]; ok {
			filtered = append(filtered, k)
		}
	}
	return filtered, true
}

func (h *Handler) teamFilterProxies(c *gin.Context, proxies []*database.ProxyRow) ([]*database.ProxyRow, bool) {
	memberID := teamMemberID(c)
	if memberID == 0 {
		return proxies, true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	allowed := make(map[int64]struct{}, len(scope.ProxyIDs))
	for _, id := range scope.ProxyIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]*database.ProxyRow, 0, len(proxies))
	for _, p := range proxies {
		if _, ok := allowed[p.ID]; ok {
			filtered = append(filtered, p)
		}
	}
	return filtered, true
}

// teamApplyUsageScope 把子管理的 API Key 归属集合注入用量筛选，避免跨代理泄漏。
func (h *Handler) teamApplyUsageScope(c *gin.Context, filter *database.UsageLogFilter) bool {
	memberID := teamMemberID(c)
	if memberID == 0 || filter == nil {
		return true
	}
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil {
		writeInternalError(c, err)
		return false
	}
	filter.TeamKeyIDs = scope.KeyIDs
	return true
}

func (h *Handler) teamUsageKeyIDs(c *gin.Context) []int64 {
	memberID := teamMemberID(c)
	if memberID == 0 {
		return nil
	}
	// 子管理没有自己的 Key 时返回 {-1}，避免变长参数缺省时被当成“不限制”。
	scope, err := h.db.ListTeamAssetIDs(c.Request.Context(), memberID)
	if err != nil || len(scope.KeyIDs) == 0 {
		return []int64{-1}
	}
	return scope.KeyIDs
}

func teamScopeMessage(c *gin.Context, message string) string {
	if teamRoleFromContext(c) == "member" {
		return i18n.ForRequest(c.Request, message)
	}
	return message
}
