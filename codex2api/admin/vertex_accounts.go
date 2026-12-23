package admin

// Vertex AI 账号管理:GCP Service Account JSON 上号、Vertex Express API Key 上号、
// 批量导入、导出与模型拉取。
//
// 凭据形态:
//   - service_account: {project_id, client_email, private_key, private_key_id, client_id}
//     网关用私钥签 RS256 JWT 换 Google access token(见 auth/vertex_account.go)。
//   - api_key: Vertex Express 模式的 API Key,直接以 x-goog-api-key 鉴权。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/codex2api/auth"
	"github.com/codex2api/database"
	"github.com/codex2api/security"
	"github.com/gin-gonic/gin"
)

func (h *Handler) invalidateVertexCaches() {
	if h == nil {
		return
	}
	h.expireAccountListSnapshot(database.UpstreamChannelVertex)
	h.accountAnalysisCacheMu.Lock()
	if h.accountAnalysisCache != nil {
		delete(h.accountAnalysisCache, database.UpstreamChannelVertex)
	}
	h.accountAnalysisCacheMu.Unlock()
}

func (h *Handler) registerVertexRoutes(api *gin.RouterGroup) {
	api.POST("/accounts/vertex", h.AddVertexAccount)
	api.PUT("/accounts/:id/vertex", h.UpdateVertexAccount)
	api.POST("/accounts/vertex/import", h.ImportVertexAccounts)
	api.GET("/accounts/vertex/export", h.ExportVertexAccounts)
	api.POST("/accounts/vertex/models", h.FetchVertexAccountModels)
}

// vertexAccountPayload 是新增/导入单个 Vertex 账号的请求体。
type vertexAccountPayload struct {
	Name string `json:"name"`
	// Email 仅在 SA 无 client_email 时作为展示身份(通常留空,由 client_email 派生)。
	Email string `json:"email"`
	// ServiceAccountJSON 是 GCP 控制台导出的整份 SA JSON(字符串或对象)。
	ServiceAccountJSON json.RawMessage   `json:"service_account_json"`
	APIKey             string            `json:"api_key"`
	ProjectID          string            `json:"project_id"`
	ClientEmail        string            `json:"client_email"`
	PrivateKey         string            `json:"private_key"`
	PrivateKeyID       string            `json:"private_key_id"`
	ClientID           string            `json:"client_id"`
	Region             string            `json:"region"`
	BaseURL            string            `json:"base_url"`
	ProxyURL           string            `json:"proxy_url"`
	Models             []string          `json:"models"`
	ModelMapping       string            `json:"model_mapping"`
	CustomHeaders      map[string]string `json:"custom_headers"`
}

type vertexCreateResult struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	AuthKind    string `json:"auth_kind"`
	ProjectID   string `json:"project_id,omitempty"`
	ClientEmail string `json:"client_email,omitempty"`
	Region      string `json:"region"`
}

// vertexAuthKindFromRow 返回账号的接入形态,供列表筛选与展示。
func vertexAuthKindFromRow(row *database.AccountRow, isVertex bool) string {
	if !isVertex || row == nil {
		return ""
	}
	if kind := strings.TrimSpace(row.GetCredential(auth.VertexAuthKindCredentialKey)); kind != "" {
		return kind
	}
	if strings.TrimSpace(row.GetCredential(auth.VertexPrivateKeyCredentialKey)) != "" {
		return auth.VertexAuthKindServiceAccount
	}
	if strings.TrimSpace(row.GetCredential("api_key")) != "" {
		return auth.VertexAuthKindAPIKey
	}
	return ""
}

func vertexRowString(row *database.AccountRow, key string, isVertex bool) string {
	if !isVertex || row == nil {
		return ""
	}
	return strings.TrimSpace(row.GetCredential(key))
}

// resolveVertexServiceAccount 合并三种输入来源:整份 SA JSON 优先,其次逐字段。
func resolveVertexServiceAccount(payload vertexAccountPayload) (auth.VertexServiceAccount, error) {
	raw := strings.TrimSpace(string(payload.ServiceAccountJSON))
	if raw != "" && raw != "null" {
		// 前端可能把 JSON 作为字符串提交,也可能直接提交对象。
		var text string
		if json.Unmarshal(payload.ServiceAccountJSON, &text) == nil && strings.TrimSpace(text) != "" {
			raw = strings.TrimSpace(text)
		}
		sa, err := auth.ParseVertexServiceAccount([]byte(raw))
		if err != nil {
			return auth.VertexServiceAccount{}, err
		}
		return sa, nil
	}
	if strings.TrimSpace(payload.PrivateKey) == "" {
		return auth.VertexServiceAccount{}, nil
	}
	projectID := strings.TrimSpace(payload.ProjectID)
	if projectID == "" {
		return auth.VertexServiceAccount{}, fmt.Errorf("project_id 不能为空")
	}
	clientEmail := strings.TrimSpace(payload.ClientEmail)
	if clientEmail == "" {
		return auth.VertexServiceAccount{}, fmt.Errorf("client_email 不能为空")
	}
	return auth.VertexServiceAccount{
		ProjectID:    projectID,
		ClientEmail:  clientEmail,
		PrivateKey:   strings.TrimSpace(payload.PrivateKey),
		PrivateKeyID: strings.TrimSpace(payload.PrivateKeyID),
		ClientID:     strings.TrimSpace(payload.ClientID),
		AuthKind:     auth.VertexAuthKindServiceAccount,
	}, nil
}

// findDuplicateVertexAccount 按 SA 身份(项目 + 服务账号邮箱)或 API Key 查重。
func (h *Handler) findDuplicateVertexAccount(ctx context.Context, sa auth.VertexServiceAccount, apiKey string, excludeID int64) (int64, error) {
	rows, err := h.db.ListActiveByChannel(ctx, database.UpstreamChannelVertex)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if row == nil || row.ID == excludeID {
			continue
		}
		if apiKey != "" && strings.TrimSpace(row.GetCredential("api_key")) == apiKey {
			return row.ID, nil
		}
		if sa.ProjectID == "" {
			continue
		}
		sameProject := strings.EqualFold(strings.TrimSpace(row.GetCredential(auth.VertexProjectIDCredentialKey)), sa.ProjectID)
		sameEmail := strings.EqualFold(strings.TrimSpace(row.GetCredential(auth.VertexClientEmailCredentialKey)), sa.ClientEmail)
		if sameProject && sameEmail {
			return row.ID, nil
		}
	}
	return 0, nil
}

func sanitizeVertexCustomHeaders(headers map[string]string) (map[string]string, error) {
	if len(headers) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		name := strings.TrimSpace(k)
		if name == "" {
			continue
		}
		if strings.ContainsAny(name, "\r\n") || strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("custom_headers 包含非法换行符: %s", name)
		}
		switch strings.ToLower(name) {
		case "authorization", "x-goog-api-key", "x-goog-user-project":
			return nil, fmt.Errorf("custom_headers 不允许覆盖网关鉴权头: %s", name)
		}
		out[name] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// probeVertexServiceAccountLive 在写库前用真实换票证明服务账号仍然存在且私钥有效。
// 只做「能否换到 access token」这一件事:换不到就说明 Google 已删号或私钥作废,
// 这样的账号入库只会显示成可用却永远请求失败。
// 网络类错误不阻断入库(否则离线部署永远加不上号),只有 Google 明确拒绝才拒绝。
func (h *Handler) probeVertexServiceAccountLive(ctx context.Context, sa auth.VertexServiceAccount, proxyURL string) error {
	if strings.TrimSpace(sa.PrivateKey) == "" {
		return nil
	}
	if h != nil && h.probeVertexServiceAccount != nil {
		return h.probeVertexServiceAccount(ctx, sa, proxyURL)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, _, err := auth.FetchVertexAccessToken(probeCtx, sa, proxyURL); err != nil {
		message := err.Error()
		if strings.Contains(message, "换票失败") {
			return fmt.Errorf("该服务账号无法从 Google 换取访问令牌，可能已被删除或私钥已作废: %s", message)
		}
		log.Printf("[vertex] 换票探测未能完成（按网络问题放行）: %v", err)
	}
	return nil
}

func (h *Handler) createVertexAccount(ctx context.Context, payload vertexAccountPayload) (*vertexCreateResult, int, error) {
	if h == nil || h.db == nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("Vertex 账号存储未初始化")
	}
	apiKey := strings.TrimSpace(payload.APIKey)
	sa, err := resolveVertexServiceAccount(payload)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	if apiKey == "" && sa.PrivateKey == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("请提供服务账号 JSON(project_id/client_email/private_key)或 API Key")
	}
	if apiKey != "" && sa.PrivateKey != "" {
		return nil, http.StatusBadRequest, fmt.Errorf("服务账号 JSON 与 API Key 只能二选一")
	}
	proxyURL := strings.TrimSpace(payload.ProxyURL)
	if proxyURL != "" {
		if err := security.ValidateProxyURL(proxyURL); err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("代理 URL 无效")
		}
	}
	customHeaders, err := sanitizeVertexCustomHeaders(payload.CustomHeaders)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	if existing, err := h.findDuplicateVertexAccount(ctx, sa, apiKey, 0); err != nil {
		return nil, http.StatusInternalServerError, err
	} else if existing > 0 {
		return nil, http.StatusConflict, fmt.Errorf("Vertex 账号已存在 (id=%d)", existing)
	}
	if err := h.probeVertexServiceAccountLive(ctx, sa, strings.TrimSpace(payload.ProxyURL)); err != nil {
		return nil, http.StatusBadRequest, err
	}

	region := auth.NormalizeVertexRegion(payload.Region)
	authKind := auth.VertexAuthKindAPIKey
	if sa.PrivateKey != "" {
		authKind = auth.VertexAuthKindServiceAccount
	}
	name := strings.TrimSpace(payload.Name)
	email := strings.TrimSpace(payload.Email)
	if email == "" {
		email = sa.ClientEmail
	}
	if name == "" {
		switch {
		case email != "":
			name = email
		case apiKey != "":
			suffix := apiKey
			if len(suffix) > 6 {
				suffix = suffix[len(suffix)-6:]
			}
			name = "vertex-" + suffix
		default:
			name = "vertex-" + sa.ProjectID
		}
	}

	creds := map[string]any{
		"upstream_type":                  auth.UpstreamVertex,
		auth.VertexAuthKindCredentialKey: authKind,
		auth.VertexRegionCredentialKey:   region,
		"plan_type":                      "vertex",
	}
	if email != "" {
		creds["email"] = email
	}
	if apiKey != "" {
		creds["api_key"] = apiKey
	}
	if sa.PrivateKey != "" {
		creds[auth.VertexProjectIDCredentialKey] = sa.ProjectID
		creds[auth.VertexClientEmailCredentialKey] = sa.ClientEmail
		creds[auth.VertexPrivateKeyCredentialKey] = sa.PrivateKey
		if sa.PrivateKeyID != "" {
			creds[auth.VertexPrivateKeyIDCredentialKey] = sa.PrivateKeyID
		}
		if sa.ClientID != "" {
			creds[auth.VertexClientIDCredentialKey] = sa.ClientID
		}
	}
	if baseURL := strings.TrimRight(strings.TrimSpace(payload.BaseURL), "/"); baseURL != "" {
		creds["base_url"] = baseURL
	}
	if models := normalizeVertexModels(payload.Models); len(models) > 0 {
		creds["models"] = models
	}
	if mapping := strings.TrimSpace(payload.ModelMapping); mapping != "" {
		creds["model_mapping"] = mapping
	}
	if len(customHeaders) > 0 {
		creds["custom_headers"] = customHeaders
	}

	id, err := h.db.InsertAccountWithCredentials(ctx, name, creds, proxyURL)
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("保存 Vertex 账号失败: %w", err)
	}
	if h.store != nil {
		if loadErr := h.store.LoadAccountByID(ctx, id); loadErr != nil {
			log.Printf("[vertex] 加载新账号 %d 到号池失败: %v", id, loadErr)
		}
	}
	h.invalidateVertexCaches()
	return &vertexCreateResult{ID: id, Name: name, AuthKind: authKind, ProjectID: sa.ProjectID, ClientEmail: sa.ClientEmail, Region: region}, http.StatusOK, nil
}

// normalizeVertexModels 去空去重,保留原始大小写(模型 ID 大小写敏感)。
func normalizeVertexModels(models []string) []string {
	out := make([]string, 0, len(models))
	seen := make(map[string]struct{}, len(models))
	for _, raw := range models {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, id)
	}
	return out
}

// AddVertexAccount POST /api/accounts/vertex
func (h *Handler) AddVertexAccount(c *gin.Context) {
	var req vertexAccountPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	res, status, err := h.createVertexAccount(c.Request.Context(), req)
	if err != nil {
		writeError(c, status, err.Error())
		return
	}
	writeLocalizedJSON(c, http.StatusOK, res)
}

// UpdateVertexAccount PUT /api/accounts/:id/vertex
func (h *Handler) UpdateVertexAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest, "无效的账号 ID")
		return
	}
	row, err := h.db.GetAccountByID(c.Request.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row == nil) {
		writeError(c, http.StatusNotFound, "账号不存在")
		return
	}
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(row.GetCredential("upstream_type")), auth.UpstreamVertex) {
		writeError(c, http.StatusBadRequest, "该账号不是 Vertex 渠道账号")
		return
	}
	var req struct {
		Name               *string            `json:"name"`
		Email              *string            `json:"email"`
		ServiceAccountJSON json.RawMessage    `json:"service_account_json"`
		APIKey             *string            `json:"api_key"`
		Region             *string            `json:"region"`
		BaseURL            *string            `json:"base_url"`
		ProxyURL           *string            `json:"proxy_url"`
		Models             *[]string          `json:"models"`
		ModelMapping       *string            `json:"model_mapping"`
		CustomHeaders      *map[string]string `json:"custom_headers"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	creds := map[string]any{}
	if req.ServiceAccountJSON != nil {
		sa, saErr := resolveVertexServiceAccount(vertexAccountPayload{ServiceAccountJSON: req.ServiceAccountJSON})
		if saErr != nil {
			writeError(c, http.StatusBadRequest, saErr.Error())
			return
		}
		if sa.PrivateKey == "" {
			writeError(c, http.StatusBadRequest, "服务账号 JSON 不完整")
			return
		}
		if existing, dupErr := h.findDuplicateVertexAccount(c.Request.Context(), sa, "", id); dupErr != nil {
			writeError(c, http.StatusInternalServerError, dupErr.Error())
			return
		} else if existing > 0 {
			writeError(c, http.StatusConflict, fmt.Sprintf("Vertex 账号已存在 (id=%d)", existing))
			return
		}
		probeProxy := ""
		if req.ProxyURL != nil {
			probeProxy = strings.TrimSpace(*req.ProxyURL)
		}
		if probeErr := h.probeVertexServiceAccountLive(c.Request.Context(), sa, probeProxy); probeErr != nil {
			writeError(c, http.StatusBadRequest, probeErr.Error())
			return
		}
		creds[auth.VertexAuthKindCredentialKey] = auth.VertexAuthKindServiceAccount
		creds[auth.VertexProjectIDCredentialKey] = sa.ProjectID
		creds[auth.VertexClientEmailCredentialKey] = sa.ClientEmail
		creds[auth.VertexPrivateKeyCredentialKey] = sa.PrivateKey
		creds[auth.VertexPrivateKeyIDCredentialKey] = sa.PrivateKeyID
		creds[auth.VertexClientIDCredentialKey] = sa.ClientID
		// 换私钥即换身份:旧派生令牌必须丢弃,否则会带着上一位服务账号的权限继续请求。
		creds["access_token"] = ""
		creds["expires_at"] = ""
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		newKey := strings.TrimSpace(*req.APIKey)
		if existing, dupErr := h.findDuplicateVertexAccount(c.Request.Context(), auth.VertexServiceAccount{}, newKey, id); dupErr != nil {
			writeError(c, http.StatusInternalServerError, dupErr.Error())
			return
		} else if existing > 0 {
			writeError(c, http.StatusConflict, fmt.Sprintf("Vertex API Key 已存在 (id=%d)", existing))
			return
		}
		creds["api_key"] = newKey
		creds[auth.VertexAuthKindCredentialKey] = auth.VertexAuthKindAPIKey
	}
	if req.Region != nil {
		creds[auth.VertexRegionCredentialKey] = auth.NormalizeVertexRegion(*req.Region)
	}
	if req.BaseURL != nil {
		creds["base_url"] = strings.TrimRight(strings.TrimSpace(*req.BaseURL), "/")
	}
	if req.Email != nil {
		creds["email"] = strings.TrimSpace(*req.Email)
	}
	if req.Models != nil {
		creds["models"] = normalizeVertexModels(*req.Models)
	}
	if req.ModelMapping != nil {
		creds["model_mapping"] = strings.TrimSpace(*req.ModelMapping)
	}
	if req.CustomHeaders != nil {
		headers, headerErr := sanitizeVertexCustomHeaders(*req.CustomHeaders)
		if headerErr != nil {
			writeError(c, http.StatusBadRequest, headerErr.Error())
			return
		}
		creds["custom_headers"] = headers
	}

	var proxyURL *string
	if req.ProxyURL != nil {
		trimmed := strings.TrimSpace(*req.ProxyURL)
		if trimmed != "" {
			if err := security.ValidateProxyURL(trimmed); err != nil {
				writeError(c, http.StatusBadRequest, "代理 URL 无效")
				return
			}
		}
		proxyURL = &trimmed
	}

	if len(creds) > 0 {
		if err := h.db.UpdateCredentials(c.Request.Context(), id, creds); err != nil {
			writeError(c, http.StatusInternalServerError, "更新 Vertex 凭据失败: "+err.Error())
			return
		}
	}
	if proxyURL != nil {
		if err := h.db.SetAccountProxyURLs(c.Request.Context(), map[int64]string{id: *proxyURL}); err != nil {
			writeError(c, http.StatusInternalServerError, "更新代理失败: "+err.Error())
			return
		}
		if h.store != nil {
			h.store.ApplyAccountProxyURL(id, *proxyURL)
		}
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		if err := h.db.UpdateAccountName(c.Request.Context(), id, strings.TrimSpace(*req.Name)); err != nil {
			writeError(c, http.StatusInternalServerError, "更新账号名称失败: "+err.Error())
			return
		}
	}
	if h.store != nil {
		if reloadErr := h.store.LoadAccountByID(c.Request.Context(), id); reloadErr != nil {
			writeError(c, http.StatusInternalServerError, "配置已保存，但刷新运行时账号失败")
			return
		}
	}
	h.invalidateVertexCaches()
	c.JSON(http.StatusOK, gin.H{"id": id, "updated": true})
}

// parseVertexImportEntries 兼容三种导入输入:
//  1. 整份 GCP Service Account JSON(单个对象或对象数组)
//  2. 模型码头/Sub2API 风格导出 {accounts: [{platform: "vertex", credentials: {...}}]}
//  3. 每行一条 Vertex Express API Key
func parseVertexImportEntries(content any, defaultRegion, defaultProxyURL string) ([]vertexAccountPayload, error) {
	if text, ok := content.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return nil, fmt.Errorf("导入内容为空")
		}
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var decoded any
			if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
				return nil, fmt.Errorf("导入 JSON 解析失败: %w", err)
			}
			content = decoded
		} else {
			out := make([]vertexAccountPayload, 0)
			for _, line := range strings.Split(trimmed, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				out = append(out, vertexAccountPayload{APIKey: line, Region: defaultRegion, ProxyURL: defaultProxyURL})
			}
			if len(out) == 0 {
				return nil, fmt.Errorf("未识别到有效的 Vertex API Key")
			}
			return out, nil
		}
	}

	var rawItems []any
	switch typed := content.(type) {
	case map[string]any:
		if list, ok := typed["accounts"].([]any); ok {
			rawItems = list
		} else {
			rawItems = []any{typed}
		}
	case []any:
		rawItems = typed
	default:
		return nil, fmt.Errorf("无法识别的导入格式")
	}

	out := make([]vertexAccountPayload, 0, len(rawItems))
	for i, raw := range rawItems {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("第 %d 项不是对象", i+1)
		}
		// 混合平台的导出文件:非 vertex 条目直接跳过。
		if platform := strings.ToLower(firstNonEmptyAdminStr(stringFieldOf(entry, "platform"), stringFieldOf(entry, "upstream_type"))); platform != "" && platform != "vertex" && platform != "vertex_ai" && platform != "vertex-ai" {
			continue
		}
		cred := entry
		if nested, ok := entry["credentials"].(map[string]any); ok {
			cred = nested
		}
		item := vertexAccountPayload{
			Name:         firstNonEmptyAdminStr(stringFieldOf(entry, "name"), stringFieldOf(cred, "name")),
			Email:        firstNonEmptyAdminStr(stringFieldOf(entry, "email"), stringFieldOf(cred, "email")),
			APIKey:       firstNonEmptyAdminStr(stringFieldOf(cred, "api_key"), stringFieldOf(entry, "api_key")),
			ProjectID:    firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexProjectIDCredentialKey), stringFieldOf(entry, auth.VertexProjectIDCredentialKey)),
			ClientEmail:  firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexClientEmailCredentialKey), stringFieldOf(entry, auth.VertexClientEmailCredentialKey)),
			PrivateKey:   firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexPrivateKeyCredentialKey), stringFieldOf(entry, auth.VertexPrivateKeyCredentialKey)),
			PrivateKeyID: firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexPrivateKeyIDCredentialKey), stringFieldOf(entry, auth.VertexPrivateKeyIDCredentialKey)),
			ClientID:     firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexClientIDCredentialKey), stringFieldOf(entry, auth.VertexClientIDCredentialKey)),
			Region:       firstNonEmptyAdminStr(stringFieldOf(cred, auth.VertexRegionCredentialKey), stringFieldOf(entry, auth.VertexRegionCredentialKey), defaultRegion),
			BaseURL:      firstNonEmptyAdminStr(stringFieldOf(cred, "base_url"), stringFieldOf(entry, "base_url")),
			ProxyURL:     firstNonEmptyAdminStr(stringFieldOf(entry, "proxy_url"), stringFieldOf(cred, "proxy_url"), defaultProxyURL),
			ModelMapping: firstNonEmptyAdminStr(stringFieldOf(cred, "model_mapping"), stringFieldOf(entry, "model_mapping")),
		}
		// 整份 SA JSON 作为字段一起带过来时保留原文,交给统一解析。
		if rawSA, ok := firstNonNil(cred["service_account_json"], cred["service_account"], entry["service_account_json"]).(string); ok && strings.TrimSpace(rawSA) != "" {
			encoded, _ := json.Marshal(strings.TrimSpace(rawSA))
			item.ServiceAccountJSON = encoded
		} else if item.PrivateKey != "" {
			// 逐字段形态:直接走 resolveVertexServiceAccount 的字段分支。
		}
		if rawModels, ok := cred["models"].([]any); ok {
			for _, m := range rawModels {
				if s, ok := m.(string); ok && strings.TrimSpace(s) != "" {
					item.Models = append(item.Models, strings.TrimSpace(s))
				}
			}
		}
		if rawHeaders, ok := cred["custom_headers"].(map[string]any); ok {
			item.CustomHeaders = make(map[string]string, len(rawHeaders))
			for hk, hv := range rawHeaders {
				if s, ok := hv.(string); ok {
					item.CustomHeaders[hk] = s
				}
			}
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未找到可导入的 Vertex 账号")
	}
	return out, nil
}

func stringFieldOf(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// ImportVertexAccounts POST /api/accounts/vertex/import
func (h *Handler) ImportVertexAccounts(c *gin.Context) {
	var req struct {
		Content  any    `json:"content"`
		Region   string `json:"region"`
		ProxyURL string `json:"proxy_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	entries, err := parseVertexImportEntries(req.Content, req.Region, req.ProxyURL)
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	type importItemResult struct {
		Index  int    `json:"index"`
		ID     int64  `json:"id,omitempty"`
		Name   string `json:"name,omitempty"`
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	}
	results := make([]importItemResult, 0, len(entries))
	imported, duplicates, failed := 0, 0, 0
	for i, item := range entries {
		res, status, createErr := h.createVertexAccount(c.Request.Context(), item)
		if createErr != nil {
			st := "failed"
			if status == http.StatusConflict {
				st = "duplicate"
				duplicates++
			} else {
				failed++
			}
			results = append(results, importItemResult{Index: i + 1, Name: item.Name, Status: st, Error: createErr.Error()})
			continue
		}
		imported++
		results = append(results, importItemResult{Index: i + 1, ID: res.ID, Name: res.Name, Status: "imported"})
	}
	writeLocalizedJSON(c, http.StatusOK, gin.H{
		"total":      len(entries),
		"imported":   imported,
		"duplicates": duplicates,
		"failed":     failed,
		"results":    results,
	})
}

// ExportVertexAccounts GET /api/accounts/vertex/export
// 私钥不进导出文件:导出的是可重新导入的身份字段(不含 private_key)。
func (h *Handler) ExportVertexAccounts(c *gin.Context) {
	rows, err := h.db.ListActiveByChannel(c.Request.Context(), database.UpstreamChannelVertex)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "读取 Vertex 账号失败: "+err.Error())
		return
	}
	idFilter := map[int64]bool{}
	if idsParam := strings.TrimSpace(c.Query("ids")); idsParam != "" {
		for _, part := range strings.Split(idsParam, ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
				idFilter[id] = true
			}
		}
	}
	type exportEntry struct {
		ID            int64             `json:"id"`
		Name          string            `json:"name"`
		Email         string            `json:"email,omitempty"`
		Platform      string            `json:"platform"`
		AuthKind      string            `json:"auth_kind"`
		APIKey        string            `json:"api_key,omitempty"`
		ProjectID     string            `json:"project_id,omitempty"`
		ClientEmail   string            `json:"client_email,omitempty"`
		Region        string            `json:"region"`
		BaseURL       string            `json:"base_url,omitempty"`
		ProxyURL      string            `json:"proxy_url,omitempty"`
		Models        []string          `json:"models,omitempty"`
		ModelMapping  string            `json:"model_mapping,omitempty"`
		CustomHeaders map[string]string `json:"custom_headers,omitempty"`
	}
	exported := make([]exportEntry, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if len(idFilter) > 0 && !idFilter[row.ID] {
			continue
		}
		exported = append(exported, exportEntry{
			ID:            row.ID,
			Name:          row.Name,
			Email:         strings.TrimSpace(row.GetCredential("email")),
			Platform:      auth.UpstreamVertex,
			AuthKind:      vertexAuthKindFromRow(row, true),
			APIKey:        strings.TrimSpace(row.GetCredential("api_key")),
			ProjectID:     strings.TrimSpace(row.GetCredential(auth.VertexProjectIDCredentialKey)),
			ClientEmail:   strings.TrimSpace(row.GetCredential(auth.VertexClientEmailCredentialKey)),
			Region:        auth.NormalizeVertexRegion(row.GetCredential(auth.VertexRegionCredentialKey)),
			BaseURL:       strings.TrimSpace(row.GetCredential("base_url")),
			ProxyURL:      strings.TrimSpace(row.ProxyURL),
			Models:        row.GetCredentialStringSlice("models"),
			ModelMapping:  strings.TrimSpace(row.GetCredential("model_mapping")),
			CustomHeaders: row.GetCredentialStringMap("custom_headers"),
		})
	}
	payload, _ := json.MarshalIndent(map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"note":        "private_key 不导出;重新导入时需补回服务账号 JSON",
		"accounts":    exported,
	}, "", "  ")
	filename := fmt.Sprintf("vertex-accounts-%s.json", time.Now().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", payload)
}

// FetchVertexAccountModels POST /api/accounts/vertex/models
// 用账号凭据探测 Vertex 可用模型:先换票,再列举 publisher 模型目录。
// 未配置凭据时只返回内置的默认模型集合。
func (h *Handler) FetchVertexAccountModels(c *gin.Context) {
	var req struct {
		AccountID int64 `json:"account_id" binding:"gte=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.AccountID <= 0 {
		c.JSON(http.StatusOK, gin.H{"models": auth.VertexDefaultModelIDs()})
		return
	}
	acc := h.store.FindByID(req.AccountID)
	if acc == nil || !acc.IsVertex() {
		writeError(c, http.StatusBadRequest, "该账号不是 Vertex 渠道账号")
		return
	}
	models := auth.VertexAccountModelIDs(acc)
	c.JSON(http.StatusOK, gin.H{"models": models})
}
