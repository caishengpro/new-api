package admin

// AWS Bedrock 账号管理:IAM Access Key 上号、Bedrock API Key 上号、批量导入、
// 导出与模型拉取。
//
// 凭据形态:
//   - access_key: {bedrock_access_key_id, bedrock_secret_access_key, bedrock_session_token?}
//     网关对每个请求现签 SigV4(见 auth/bedrock_account.go)。
//   - api_key: Bedrock API Key,直接以 Authorization: Bearer 鉴权。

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

func (h *Handler) invalidateBedrockCaches() {
	if h == nil {
		return
	}
	h.expireAccountListSnapshot(database.UpstreamChannelBedrock)
	h.accountAnalysisCacheMu.Lock()
	if h.accountAnalysisCache != nil {
		delete(h.accountAnalysisCache, database.UpstreamChannelBedrock)
	}
	h.accountAnalysisCacheMu.Unlock()
}

func (h *Handler) registerBedrockRoutes(api *gin.RouterGroup) {
	api.POST("/accounts/bedrock", h.AddBedrockAccount)
	api.PUT("/accounts/:id/bedrock", h.UpdateBedrockAccount)
	api.POST("/accounts/bedrock/import", h.ImportBedrockAccounts)
	api.GET("/accounts/bedrock/export", h.ExportBedrockAccounts)
	api.POST("/accounts/bedrock/models", h.FetchBedrockAccountModels)
}

// bedrockAccountPayload 是新增/导入单个 Bedrock 账号的请求体。
type bedrockAccountPayload struct {
	Name string `json:"name"`
	// Email 仅作展示身份(通常留空,由 Access Key ID 派生)。
	Email         string            `json:"email"`
	APIKey        string            `json:"api_key"`
	AuthKind      string            `json:"auth_kind"`
	Region        string            `json:"region"`
	AccessKeyID   string            `json:"access_key_id"`
	SecretKey     string            `json:"secret_access_key"`
	SessionToken  string            `json:"session_token"`
	BaseURL       string            `json:"base_url"`
	ProxyURL      string            `json:"proxy_url"`
	Models        []string          `json:"models"`
	ModelMapping  string            `json:"model_mapping"`
	CustomHeaders map[string]string `json:"custom_headers"`
}

type bedrockCreateResult struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	AuthKind    string `json:"auth_kind"`
	Region      string `json:"region"`
	AccessKeyID string `json:"access_key_id,omitempty"`
}

// bedrockAuthKindFromRow 返回账号的接入形态,供列表筛选与展示。
func bedrockAuthKindFromRow(row *database.AccountRow, isBedrock bool) string {
	if !isBedrock || row == nil {
		return ""
	}
	if kind := strings.TrimSpace(row.GetCredential(auth.BedrockAuthKindCredentialKey)); kind != "" {
		return kind
	}
	if strings.TrimSpace(row.GetCredential(auth.BedrockAccessKeyIDCredentialKey)) != "" {
		return auth.BedrockAuthKindAccessKey
	}
	if strings.TrimSpace(row.GetCredential("api_key")) != "" {
		return auth.BedrockAuthKindAPIKey
	}
	return ""
}

// bedrockRowString 只在账号确实属于 Bedrock 时读取凭据,避免把别的渠道字段串进来。
func bedrockRowString(row *database.AccountRow, key string, isBedrock bool) string {
	if !isBedrock || row == nil {
		return ""
	}
	return strings.TrimSpace(row.GetCredential(key))
}

func sanitizeBedrockCustomHeaders(headers map[string]string) (map[string]string, error) {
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
		case "authorization", "x-amz-date", "x-amz-security-token", "x-amz-content-sha256", "host":
			return nil, fmt.Errorf("custom_headers 不允许覆盖网关鉴权头: %s", name)
		}
		out[name] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// findDuplicateBedrockAccount 按 Access Key ID 或 API Key 查重。
func (h *Handler) findDuplicateBedrockAccount(ctx context.Context, accessKeyID, apiKey string, excludeID int64) (int64, error) {
	rows, err := h.db.ListActiveByChannel(ctx, database.UpstreamChannelBedrock)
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
		if accessKeyID == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(row.GetCredential(auth.BedrockAccessKeyIDCredentialKey)), accessKeyID) {
			return row.ID, nil
		}
	}
	return 0, nil
}

func (h *Handler) createBedrockAccount(ctx context.Context, payload bedrockAccountPayload) (*bedrockCreateResult, int, error) {
	if h == nil || h.db == nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("Bedrock 账号存储未初始化")
	}
	apiKey := strings.TrimSpace(payload.APIKey)
	accessKeyID := strings.TrimSpace(payload.AccessKeyID)
	secretKey := strings.TrimSpace(payload.SecretKey)
	if apiKey == "" && (accessKeyID == "" || secretKey == "") {
		return nil, http.StatusBadRequest, fmt.Errorf("请提供 Access Key ID + Secret Access Key,或 Bedrock API Key")
	}
	if apiKey != "" && accessKeyID != "" {
		return nil, http.StatusBadRequest, fmt.Errorf("Access Key 与 API Key 只能二选一")
	}
	proxyURL := strings.TrimSpace(payload.ProxyURL)
	if proxyURL != "" {
		if err := security.ValidateProxyURL(proxyURL); err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("代理 URL 无效")
		}
	}
	customHeaders, err := sanitizeBedrockCustomHeaders(payload.CustomHeaders)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	if existing, err := h.findDuplicateBedrockAccount(ctx, accessKeyID, apiKey, 0); err != nil {
		return nil, http.StatusInternalServerError, err
	} else if existing > 0 {
		return nil, http.StatusConflict, fmt.Errorf("Bedrock 账号已存在 (id=%d)", existing)
	}

	region := auth.NormalizeBedrockRegion(payload.Region)
	authKind := auth.BedrockAuthKindAPIKey
	if accessKeyID != "" {
		authKind = auth.BedrockAuthKindAccessKey
	}
	name := strings.TrimSpace(payload.Name)
	email := strings.TrimSpace(payload.Email)
	if email == "" && accessKeyID != "" {
		email = accessKeyID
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
			name = "bedrock-" + suffix
		default:
			name = "bedrock"
		}
	}

	creds := map[string]any{
		"upstream_type":                   auth.UpstreamBedrock,
		auth.BedrockAuthKindCredentialKey: authKind,
		auth.BedrockRegionCredentialKey:   region,
		"plan_type":                       "bedrock",
	}
	if email != "" {
		creds["email"] = email
	}
	if apiKey != "" {
		creds["api_key"] = apiKey
	}
	if accessKeyID != "" {
		creds[auth.BedrockAccessKeyIDCredentialKey] = accessKeyID
		creds[auth.BedrockSecretKeyCredentialKey] = secretKey
		if token := strings.TrimSpace(payload.SessionToken); token != "" {
			creds[auth.BedrockSessionTokenCredentialKey] = token
		}
	}
	if baseURL := strings.TrimRight(strings.TrimSpace(payload.BaseURL), "/"); baseURL != "" {
		creds["base_url"] = baseURL
	}
	if models := normalizeBedrockModels(payload.Models); len(models) > 0 {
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
		return nil, http.StatusInternalServerError, fmt.Errorf("保存 Bedrock 账号失败: %w", err)
	}
	if h.store != nil {
		if loadErr := h.store.LoadAccountByID(ctx, id); loadErr != nil {
			log.Printf("[bedrock] 加载新账号 %d 到号池失败: %v", id, loadErr)
		}
	}
	h.invalidateBedrockCaches()
	return &bedrockCreateResult{ID: id, Name: name, AuthKind: authKind, Region: region, AccessKeyID: accessKeyID}, http.StatusOK, nil
}

// normalizeBedrockModels 去空去重,保留原始大小写(模型 ID 大小写敏感)。
func normalizeBedrockModels(models []string) []string {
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

// AddBedrockAccount POST /api/accounts/bedrock
func (h *Handler) AddBedrockAccount(c *gin.Context) {
	var req bedrockAccountPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	res, status, err := h.createBedrockAccount(c.Request.Context(), req)
	if err != nil {
		writeError(c, status, err.Error())
		return
	}
	writeLocalizedJSON(c, http.StatusOK, res)
}

// UpdateBedrockAccount PUT /api/accounts/:id/bedrock
func (h *Handler) UpdateBedrockAccount(c *gin.Context) {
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
	if !strings.EqualFold(strings.TrimSpace(row.GetCredential("upstream_type")), auth.UpstreamBedrock) {
		writeError(c, http.StatusBadRequest, "该账号不是 Bedrock 渠道账号")
		return
	}
	var req struct {
		Name          *string            `json:"name"`
		Email         *string            `json:"email"`
		APIKey        *string            `json:"api_key"`
		Region        *string            `json:"region"`
		AccessKeyID   *string            `json:"access_key_id"`
		SecretKey     *string            `json:"secret_access_key"`
		SessionToken  *string            `json:"session_token"`
		BaseURL       *string            `json:"base_url"`
		ProxyURL      *string            `json:"proxy_url"`
		Models        *[]string          `json:"models"`
		ModelMapping  *string            `json:"model_mapping"`
		CustomHeaders *map[string]string `json:"custom_headers"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}

	creds := map[string]any{}
	if req.AccessKeyID != nil && strings.TrimSpace(*req.AccessKeyID) != "" {
		newAccessKey := strings.TrimSpace(*req.AccessKeyID)
		if existing, dupErr := h.findDuplicateBedrockAccount(c.Request.Context(), newAccessKey, "", id); dupErr != nil {
			writeError(c, http.StatusInternalServerError, dupErr.Error())
			return
		} else if existing > 0 {
			writeError(c, http.StatusConflict, fmt.Sprintf("Bedrock 账号已存在 (id=%d)", existing))
			return
		}
		creds[auth.BedrockAccessKeyIDCredentialKey] = newAccessKey
		creds[auth.BedrockAuthKindCredentialKey] = auth.BedrockAuthKindAccessKey
	}
	if req.SecretKey != nil && strings.TrimSpace(*req.SecretKey) != "" {
		creds[auth.BedrockSecretKeyCredentialKey] = strings.TrimSpace(*req.SecretKey)
	}
	if req.SessionToken != nil {
		creds[auth.BedrockSessionTokenCredentialKey] = strings.TrimSpace(*req.SessionToken)
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		newKey := strings.TrimSpace(*req.APIKey)
		if existing, dupErr := h.findDuplicateBedrockAccount(c.Request.Context(), "", newKey, id); dupErr != nil {
			writeError(c, http.StatusInternalServerError, dupErr.Error())
			return
		} else if existing > 0 {
			writeError(c, http.StatusConflict, fmt.Sprintf("Bedrock API Key 已存在 (id=%d)", existing))
			return
		}
		creds["api_key"] = newKey
		creds[auth.BedrockAuthKindCredentialKey] = auth.BedrockAuthKindAPIKey
	}
	if req.Region != nil {
		creds[auth.BedrockRegionCredentialKey] = auth.NormalizeBedrockRegion(*req.Region)
	}
	if req.BaseURL != nil {
		creds["base_url"] = strings.TrimRight(strings.TrimSpace(*req.BaseURL), "/")
	}
	if req.Email != nil {
		creds["email"] = strings.TrimSpace(*req.Email)
	}
	if req.Models != nil {
		creds["models"] = normalizeBedrockModels(*req.Models)
	}
	if req.ModelMapping != nil {
		creds["model_mapping"] = strings.TrimSpace(*req.ModelMapping)
	}
	if req.CustomHeaders != nil {
		headers, headerErr := sanitizeBedrockCustomHeaders(*req.CustomHeaders)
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
			writeError(c, http.StatusInternalServerError, "更新 Bedrock 凭据失败: "+err.Error())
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
	h.invalidateBedrockCaches()
	c.JSON(http.StatusOK, gin.H{"id": id, "updated": true})
}

// parseBedrockImportEntries 兼容三种导入输入:
//  1. 模型码头/Sub2API 风格导出 {accounts: [{platform: "bedrock", credentials: {...}}]}
//  2. 单对象或对象数组(Access Key 或 API Key)
//  3. 每行一条:API Key,或 "AKID:SECRET[:SESSION_TOKEN]"
func parseBedrockImportEntries(content any, defaultRegion, defaultProxyURL string) ([]bedrockAccountPayload, error) {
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
			out := make([]bedrockAccountPayload, 0)
			for _, line := range strings.Split(trimmed, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				parts := strings.Split(line, ":")
				if len(parts) >= 2 && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
					item := bedrockAccountPayload{
						AccessKeyID: strings.TrimSpace(parts[0]),
						SecretKey:   strings.TrimSpace(parts[1]),
						Region:      defaultRegion,
						ProxyURL:    defaultProxyURL,
					}
					if len(parts) >= 3 {
						item.SessionToken = strings.TrimSpace(strings.Join(parts[2:], ":"))
					}
					out = append(out, item)
					continue
				}
				out = append(out, bedrockAccountPayload{APIKey: line, Region: defaultRegion, ProxyURL: defaultProxyURL})
			}
			if len(out) == 0 {
				return nil, fmt.Errorf("未识别到有效的 Bedrock 凭据")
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

	out := make([]bedrockAccountPayload, 0, len(rawItems))
	for i, raw := range rawItems {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("第 %d 项不是对象", i+1)
		}
		// 混合平台的导出文件:非 bedrock 条目直接跳过。
		if platform := strings.ToLower(firstNonEmptyAdminStr(stringFieldOf(entry, "platform"), stringFieldOf(entry, "upstream_type"))); platform != "" && platform != "bedrock" && platform != "aws" && platform != "aws_bedrock" {
			continue
		}
		cred := entry
		if nested, ok := entry["credentials"].(map[string]any); ok {
			cred = nested
		}
		item := bedrockAccountPayload{
			Name:     firstNonEmptyAdminStr(stringFieldOf(entry, "name"), stringFieldOf(cred, "name")),
			Email:    firstNonEmptyAdminStr(stringFieldOf(entry, "email"), stringFieldOf(cred, "email")),
			APIKey:   firstNonEmptyAdminStr(stringFieldOf(cred, "api_key"), stringFieldOf(entry, "api_key")),
			Region:   firstNonEmptyAdminStr(stringFieldOf(cred, auth.BedrockRegionCredentialKey), stringFieldOf(cred, "region"), stringFieldOf(entry, "region"), defaultRegion),
			BaseURL:  firstNonEmptyAdminStr(stringFieldOf(cred, "base_url"), stringFieldOf(entry, "base_url")),
			ProxyURL: firstNonEmptyAdminStr(stringFieldOf(entry, "proxy_url"), stringFieldOf(cred, "proxy_url"), defaultProxyURL),
			AccessKeyID: firstNonEmptyAdminStr(
				stringFieldOf(cred, auth.BedrockAccessKeyIDCredentialKey),
				stringFieldOf(cred, "access_key_id"),
				stringFieldOf(entry, "access_key_id"),
			),
			SecretKey: firstNonEmptyAdminStr(
				stringFieldOf(cred, auth.BedrockSecretKeyCredentialKey),
				stringFieldOf(cred, "secret_access_key"),
				stringFieldOf(entry, "secret_access_key"),
			),
			SessionToken: firstNonEmptyAdminStr(
				stringFieldOf(cred, auth.BedrockSessionTokenCredentialKey),
				stringFieldOf(cred, "session_token"),
				stringFieldOf(entry, "session_token"),
			),
			ModelMapping: firstNonEmptyAdminStr(stringFieldOf(cred, "model_mapping"), stringFieldOf(entry, "model_mapping")),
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
		return nil, fmt.Errorf("未找到可导入的 Bedrock 账号")
	}
	return out, nil
}

// ImportBedrockAccounts POST /api/accounts/bedrock/import
func (h *Handler) ImportBedrockAccounts(c *gin.Context) {
	var req struct {
		Content  any    `json:"content"`
		Region   string `json:"region"`
		ProxyURL string `json:"proxy_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	entries, err := parseBedrockImportEntries(req.Content, req.Region, req.ProxyURL)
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
		res, status, createErr := h.createBedrockAccount(c.Request.Context(), item)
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

// ExportBedrockAccounts GET /api/accounts/bedrock/export
// Secret Access Key 不进导出文件:导出的是可重新导入的身份字段。
func (h *Handler) ExportBedrockAccounts(c *gin.Context) {
	rows, err := h.db.ListActiveByChannel(c.Request.Context(), database.UpstreamChannelBedrock)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "读取 Bedrock 账号失败: "+err.Error())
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
		AccessKeyID   string            `json:"access_key_id,omitempty"`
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
			Platform:      auth.UpstreamBedrock,
			AuthKind:      bedrockAuthKindFromRow(row, true),
			APIKey:        strings.TrimSpace(row.GetCredential("api_key")),
			AccessKeyID:   strings.TrimSpace(row.GetCredential(auth.BedrockAccessKeyIDCredentialKey)),
			Region:        auth.NormalizeBedrockRegion(row.GetCredential(auth.BedrockRegionCredentialKey)),
			BaseURL:       strings.TrimSpace(row.GetCredential("base_url")),
			ProxyURL:      strings.TrimSpace(row.ProxyURL),
			Models:        row.GetCredentialStringSlice("models"),
			ModelMapping:  strings.TrimSpace(row.GetCredential("model_mapping")),
			CustomHeaders: row.GetCredentialStringMap("custom_headers"),
		})
	}
	payload, _ := json.MarshalIndent(map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"note":        "secret_access_key / session_token 不导出;重新导入时需补回",
		"accounts":    exported,
	}, "", "  ")
	filename := fmt.Sprintf("bedrock-accounts-%s.json", time.Now().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", payload)
}

// FetchBedrockAccountModels POST /api/accounts/bedrock/models
// Bedrock 没有统一的模型目录端点(模型按区域与账号权限开放),因此返回账号
// 已声明或内置的保守集合。
func (h *Handler) FetchBedrockAccountModels(c *gin.Context) {
	var req struct {
		AccountID int64 `json:"account_id" binding:"gte=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.AccountID <= 0 {
		c.JSON(http.StatusOK, gin.H{"models": auth.BedrockDefaultModelIDs()})
		return
	}
	acc := h.store.FindByID(req.AccountID)
	if acc == nil || !acc.IsBedrock() {
		writeError(c, http.StatusBadRequest, "该账号不是 Bedrock 渠道账号")
		return
	}
	models := auth.BedrockAccountModelIDs(acc)
	c.JSON(http.StatusOK, gin.H{"models": models})
}
