package auth

// Google Vertex AI 账号在账号池中的运行时接线。
//
// 凭据是一个 GCP Service Account JSON 密钥:网关先用它签 RS256 JWT,再向 Google
// OAuth 端点换取短期 access token(默认 1 小时)。因此 Vertex 账号既不是纯 API Key
// (密钥本身不能直接鉴权),也不是可轮换 RT 的 OAuth 账号(私钥不变,只换派生令牌)。
//
// 私钥落在 private_key 凭据键上,已在 database.credential_crypto 的加密名单内,
// 不会以明文出现在数据库或管理台列表中。

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/codex2api/database"
)

// UpstreamVertex 是 Vertex AI 账号的 upstream_type 判别值。
const UpstreamVertex = "vertex"

// Vertex 专有凭据键。
const (
	VertexProjectIDCredentialKey    = "project_id"
	VertexClientEmailCredentialKey  = "client_email"
	VertexPrivateKeyCredentialKey   = "private_key"
	VertexPrivateKeyIDCredentialKey = "private_key_id"
	VertexClientIDCredentialKey     = "client_id"
	VertexRegionCredentialKey       = "vertex_region"
	VertexAuthKindCredentialKey     = "vertex_auth_kind"
)

const (
	// VertexAuthKindServiceAccount 是 Service Account JSON 上号形态。
	VertexAuthKindServiceAccount = "service_account"
	// VertexAuthKindAPIKey 是 Vertex Express API Key 上号形态(不带项目/私钥)。
	VertexAuthKindAPIKey = "api_key"

	VertexDefaultRegion = "global"
	// vertexTokenEndpoint 是 Service Account JWT 换票端点。
	vertexTokenEndpoint = "https://www.googleapis.com/oauth2/v4/token"
	// vertexScope 是 Vertex AI 所需的 OAuth 作用域。
	vertexScope = "https://www.googleapis.com/auth/cloud-platform"
	// vertexAssertionLifetime 是自签 JWT 的有效期,Google 允许最长 1 小时。
	vertexAssertionLifetime = 35 * time.Minute
	// vertexTokenRefreshMargin 在令牌到期前提前换新,避免请求带着将过期的令牌出发。
	vertexTokenRefreshMargin  = 5 * time.Minute
	vertexTokenRequestTimeout = 20 * time.Second
)

// VertexServiceAccount 是 Service Account JSON 的身份字段(不含运行期令牌)。
type VertexServiceAccount struct {
	ProjectID    string
	ClientEmail  string
	PrivateKey   string
	PrivateKeyID string
	ClientID     string
	Region       string
	AuthKind     string
}

// VertexCredential 是 Vertex 账号的凭据投影。
type VertexCredential struct {
	VertexServiceAccount
	// AccessToken 是从私钥派生出的短期 Google 令牌,随账号一起缓存。
	AccessToken string
	ExpiresAt   time.Time
}

// vertexTokenCache 按账号缓存派生令牌。键是 DBID + 身份指纹,换密钥即换缓存。
// 它只是性能缓存:真正的令牌也随凭据落库,重启后可直接复用。
var (
	vertexTokensMu sync.Mutex
	vertexTokens   = map[int64]vertexCachedToken{}
)

type vertexCachedToken struct {
	identity  string
	token     string
	expiresAt time.Time
	inFlight  bool
}

// ParseVertexServiceAccount 解析 GCP Service Account JSON。
// 接受官方导出文件(含 type/private_key/client_email/project_id 等字段)。
func ParseVertexServiceAccount(raw []byte) (VertexServiceAccount, error) {
	var doc struct {
		Type         string `json:"type"`
		ProjectID    string `json:"project_id"`
		PrivateKeyID string `json:"private_key_id"`
		PrivateKey   string `json:"private_key"`
		ClientEmail  string `json:"client_email"`
		ClientID     string `json:"client_id"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return VertexServiceAccount{}, fmt.Errorf("Service Account JSON 解析失败: %w", err)
	}
	if kind := strings.TrimSpace(doc.Type); kind != "" && kind != VertexAuthKindServiceAccount {
		return VertexServiceAccount{}, fmt.Errorf("不支持的凭据类型 %q,需要 service_account", kind)
	}
	sa := VertexServiceAccount{
		ProjectID:    strings.TrimSpace(doc.ProjectID),
		ClientEmail:  strings.TrimSpace(doc.ClientEmail),
		PrivateKey:   strings.TrimSpace(doc.PrivateKey),
		PrivateKeyID: strings.TrimSpace(doc.PrivateKeyID),
		ClientID:     strings.TrimSpace(doc.ClientID),
		AuthKind:     VertexAuthKindServiceAccount,
	}
	if sa.ProjectID == "" {
		return VertexServiceAccount{}, fmt.Errorf("Service Account JSON 缺少 project_id")
	}
	if sa.ClientEmail == "" {
		return VertexServiceAccount{}, fmt.Errorf("Service Account JSON 缺少 client_email")
	}
	if sa.PrivateKey == "" {
		return VertexServiceAccount{}, fmt.Errorf("Service Account JSON 缺少 private_key")
	}
	return sa, nil
}

// Identity 是令牌缓存的失效键:换密钥或换项目都必须重新换票。
func (c VertexServiceAccount) Identity() string {
	return strings.Join([]string{c.ProjectID, c.ClientEmail, c.PrivateKeyID, c.PrivateKey}, "\x00")
}

// Fingerprint 是对外展示用的短指纹(不泄露私钥内容)。
func (c VertexServiceAccount) Fingerprint() string {
	sum := sha256.Sum256([]byte(c.Identity()))
	return fmt.Sprintf("%x", sum[:6])
}

// NormalizeVertexRegion 归一化区域;空值走 global(不带区域前缀的端点)。
func NormalizeVertexRegion(raw string) string {
	region := strings.ToLower(strings.TrimSpace(raw))
	if region == "" {
		return VertexDefaultRegion
	}
	return region
}

// VertexAPIBaseURL 返回 Vertex AI 的项目级 API 基址。
// 区域端点形如 {region}-aiplatform.googleapis.com;global 不带区域前缀;
// us / eu 多区域有自己的 rep 主机名。
func VertexAPIBaseURL(baseURL, projectID, region string) string {
	projectID = strings.TrimSpace(projectID)
	region = NormalizeVertexRegion(region)
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base != "" {
		if projectID != "" {
			return fmt.Sprintf("%s/projects/%s/locations/%s", base, projectID, region)
		}
		return base
	}
	host := region + "-aiplatform.googleapis.com"
	switch region {
	case VertexDefaultRegion:
		host = "aiplatform.googleapis.com"
	case "us", "eu":
		host = "aiplatform." + region + ".rep.googleapis.com"
	}
	if projectID == "" {
		return "https://" + host + "/v1"
	}
	return fmt.Sprintf("https://%s/v1/projects/%s/locations/%s", host, projectID, region)
}

// VertexPublisherModelURL 拼接单一模型端点,例如
// .../publishers/google/models/gemini-2.5-pro:generateContent。
func VertexPublisherModelURL(baseURL, projectID, region, publisher, model, action string) string {
	return fmt.Sprintf("%s/publishers/%s/models/%s:%s",
		VertexAPIBaseURL(baseURL, projectID, region), publisher, model, action)
}

// VertexOpenSourceChatURL 是 Vertex 托管开源模型(如 Llama / DeepSeek)的
// OpenAI 兼容端点。
func VertexOpenSourceChatURL(baseURL, projectID, region string) string {
	return VertexAPIBaseURL(baseURL, projectID, region) + "/endpoints/openapi/chat/completions"
}

// parseVertexPrivateKey 解析 PEM 私钥,支持 PKCS#8 与 PKCS#1。
func parseVertexPrivateKey(raw string) (*rsa.PrivateKey, error) {
	key := strings.TrimSpace(raw)
	key = strings.ReplaceAll(key, `\n`, "\n")
	if !strings.Contains(key, "BEGIN") {
		// 有些导出把 PEM 主体压成一行,补齐头尾。
		key = "-----BEGIN PRIVATE KEY-----\n" + key + "\n-----END PRIVATE KEY-----"
	}
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return nil, fmt.Errorf("private_key 不是合法的 PEM 块")
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("private_key 不是 RSA 私钥")
		}
		return rsaKey, nil
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return rsaKey, nil
	}
	return nil, fmt.Errorf("private_key 无法解析为 PKCS#8 / PKCS#1 RSA 私钥")
}

func base64RawURL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// SignVertexAssertion 用私钥签 RS256 JWT,作为换票的 assertion。
func SignVertexAssertion(clientEmail, privateKey string, now time.Time) (string, error) {
	email := strings.TrimSpace(clientEmail)
	if email == "" {
		return "", fmt.Errorf("client_email 为空")
	}
	key, err := parseVertexPrivateKey(privateKey)
	if err != nil {
		return "", err
	}
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss":   email,
		"scope": vertexScope,
		"aud":   vertexTokenEndpoint,
		"exp":   now.Add(vertexAssertionLifetime).Unix(),
		"iat":   now.Unix(),
	})
	if err != nil {
		return "", err
	}
	signingInput := base64RawURL(header) + "." + base64RawURL(claims)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("JWT 签名失败: %w", err)
	}
	return signingInput + "." + base64RawURL(signature), nil
}

// vertexTokenHTTPClient 复用账号体系的代理与 TLS 配置。
func vertexTokenHTTPClient(proxyURL string) (*http.Client, error) {
	client, err := BuildHTTPClientChecked(proxyURL)
	if err != nil {
		return nil, err
	}
	copied := *client
	copied.Timeout = vertexTokenRequestTimeout
	return &copied, nil
}

// ExchangeVertexAccessToken 用 assertion 换取 access token 与有效期。
func ExchangeVertexAccessToken(ctx context.Context, assertion, proxyURL string) (string, time.Duration, error) {
	client, err := vertexTokenHTTPClient(proxyURL)
	if err != nil {
		return "", 0, err
	}
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, vertexTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	var payload struct {
		AccessToken string  `json:"access_token"`
		ExpiresIn   float64 `json:"expires_in"`
		Error       string  `json:"error"`
		Description string  `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", 0, fmt.Errorf("Google 换票响应解析失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(payload.AccessToken) == "" {
		reason := strings.TrimSpace(payload.Description)
		if reason == "" {
			reason = strings.TrimSpace(payload.Error)
		}
		if reason == "" {
			reason = resp.Status
		}
		return "", 0, fmt.Errorf("Google 换票失败: %s", reason)
	}
	lifetime := time.Hour
	if payload.ExpiresIn > 0 {
		lifetime = time.Duration(payload.ExpiresIn) * time.Second
	}
	return payload.AccessToken, lifetime, nil
}

// FetchVertexAccessToken 走完整链路:签 JWT → 换票。
func FetchVertexAccessToken(ctx context.Context, sa VertexServiceAccount, proxyURL string) (string, time.Duration, error) {
	assertion, err := SignVertexAssertion(sa.ClientEmail, sa.PrivateKey, time.Now())
	if err != nil {
		return "", 0, err
	}
	return ExchangeVertexAccessToken(ctx, assertion, proxyURL)
}

// VertexAccessToken 返回可用的 Google access token:内存缓存 → 已缓存令牌 →
// 现签现换。in-flight 标记让同一账号的并发请求排队等一次换票,而不是各打一个。
func (a *Account) VertexAccessToken(ctx context.Context) (string, error) {
	if a == nil {
		return "", fmt.Errorf("vertex account is nil")
	}
	a.mu.RLock()
	cred := a.Vertex
	dbID := a.DBID
	proxyURL := strings.TrimSpace(a.ProxyURL)
	if strings.TrimSpace(cred.AccessToken) != "" && time.Now().Add(vertexTokenRefreshMargin).Before(cred.ExpiresAt) {
		token := cred.AccessToken
		a.mu.RUnlock()
		return token, nil
	}
	a.mu.RUnlock()

	if cred.AuthKind == VertexAuthKindAPIKey {
		return "", fmt.Errorf("API Key 形态的 Vertex 账号无需换票")
	}
	identity := cred.Identity()
	for {
		vertexTokensMu.Lock()
		cached, ok := vertexTokens[dbID]
		if ok && cached.identity == identity && cached.token != "" && time.Now().Before(cached.expiresAt) {
			token := cached.token
			vertexTokensMu.Unlock()
			return token, nil
		}
		if ok && cached.identity == identity && cached.inFlight {
			vertexTokensMu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
			continue
		}
		vertexTokens[dbID] = vertexCachedToken{identity: identity, inFlight: true}
		vertexTokensMu.Unlock()
		break
	}

	token, lifetime, err := FetchVertexAccessToken(ctx, cred.VertexServiceAccount, proxyURL)
	if err != nil {
		vertexTokensMu.Lock()
		delete(vertexTokens, dbID)
		vertexTokensMu.Unlock()
		return "", err
	}
	expiresAt := time.Now().Add(lifetime)
	ttl := lifetime - vertexTokenRefreshMargin
	if ttl <= 0 {
		ttl = lifetime / 2
	}
	vertexTokensMu.Lock()
	vertexTokens[dbID] = vertexCachedToken{identity: identity, token: token, expiresAt: time.Now().Add(ttl)}
	vertexTokensMu.Unlock()

	a.mu.Lock()
	a.Vertex.AccessToken = token
	a.Vertex.ExpiresAt = expiresAt
	a.AccessToken = token
	a.ExpiresAt = expiresAt
	a.mu.Unlock()
	return token, nil
}

// VertexAccessToken 在账号换票后把新令牌落库,重启后无需重新换票。
func (s *Store) VertexAccessToken(ctx context.Context, acc *Account) (string, error) {
	token, err := acc.VertexAccessToken(ctx)
	if err != nil {
		return "", err
	}
	if s == nil || s.db == nil || acc == nil || acc.DBID <= 0 {
		return token, nil
	}
	acc.mu.RLock()
	expiresAt := acc.Vertex.ExpiresAt
	acc.mu.RUnlock()
	// 换票已成功,落库失败不影响本次请求。
	_ = s.db.UpdateCredentials(ctx, acc.DBID, map[string]any{
		"access_token": token,
		"expires_at":   expiresAt.Format(time.RFC3339),
	})
	return token, nil
}

// VertexCredentialFromRow 从数据库行投影 Vertex 凭据。
func VertexCredentialFromRow(row *database.AccountRow) VertexCredential {
	if row == nil {
		return VertexCredential{}
	}
	get := func(key string) string { return strings.TrimSpace(row.GetCredential(key)) }
	cred := VertexCredential{
		VertexServiceAccount: VertexServiceAccount{
			ProjectID:    get(VertexProjectIDCredentialKey),
			ClientEmail:  get(VertexClientEmailCredentialKey),
			PrivateKey:   get(VertexPrivateKeyCredentialKey),
			PrivateKeyID: get(VertexPrivateKeyIDCredentialKey),
			ClientID:     get(VertexClientIDCredentialKey),
			Region:       NormalizeVertexRegion(get(VertexRegionCredentialKey)),
			AuthKind:     get(VertexAuthKindCredentialKey),
		},
		AccessToken: get("access_token"),
	}
	if cred.AuthKind == "" {
		if cred.PrivateKey != "" {
			cred.AuthKind = VertexAuthKindServiceAccount
		} else if get("api_key") != "" {
			cred.AuthKind = VertexAuthKindAPIKey
		}
	}
	if raw := get("expires_at"); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			cred.ExpiresAt = parsed
		}
	}
	return cred
}

// applyVertexRowLocked 在装载时填充 Vertex 专有字段。调用方持有 a.mu。
func (a *Account) applyVertexRowLocked(row *database.AccountRow) {
	a.Vertex = VertexCredentialFromRow(row)
	a.Email = strings.TrimSpace(row.GetCredential("email"))
	if a.Email == "" {
		a.Email = a.Vertex.ClientEmail
	}
	if a.PlanType == "" {
		a.PlanType = "vertex"
	}
	if a.Vertex.AccessToken != "" {
		a.AccessToken = a.Vertex.AccessToken
		a.ExpiresAt = a.Vertex.ExpiresAt
	}
	if a.Status != StatusError {
		a.HealthTier = HealthTierHealthy
	}
}

func (a *Account) isVertexLocked() bool {
	if a == nil || !strings.EqualFold(strings.TrimSpace(a.UpstreamType), UpstreamVertex) {
		return false
	}
	if a.Vertex.AuthKind == VertexAuthKindAPIKey {
		return strings.TrimSpace(a.APIKey) != ""
	}
	return strings.TrimSpace(a.Vertex.PrivateKey) != "" || strings.TrimSpace(a.Vertex.AccessToken) != ""
}

// IsVertex 判断账号是否为 Vertex AI 上游账号。
func (a *Account) IsVertex() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.isVertexLocked()
}

// VertexIsAPIKey 判断账号是否走 Vertex Express API Key 形态。
func (a *Account) VertexIsAPIKey() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.isVertexLocked() && a.Vertex.AuthKind == VertexAuthKindAPIKey
}

// VertexAccountConfig 是线程安全的 Vertex 配置快照。
type VertexAccountConfig struct {
	Credential    VertexServiceAccount
	APIKey        string
	Region        string
	BaseURL       string
	ProxyURL      string
	Models        []string
	CustomHeaders map[string]string
	AccessToken   string
	ExpiresAt     time.Time
}

// VertexConfig 返回线程安全的 Vertex 配置快照。
func (a *Account) VertexConfig() VertexAccountConfig {
	if a == nil {
		return VertexAccountConfig{}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return VertexAccountConfig{
		Credential:    a.Vertex.VertexServiceAccount,
		APIKey:        strings.TrimSpace(a.APIKey),
		Region:        NormalizeVertexRegion(a.Vertex.Region),
		BaseURL:       strings.TrimRight(strings.TrimSpace(a.BaseURL), "/"),
		ProxyURL:      strings.TrimSpace(a.ProxyURL),
		Models:        cloneStringSlice(a.Models),
		CustomHeaders: cloneStringMap(a.CustomHeaders),
		AccessToken:   strings.TrimSpace(a.Vertex.AccessToken),
		ExpiresAt:     a.Vertex.ExpiresAt,
	}
}

// VertexDefaultModelIDs 是未同步目录时的保守模型集合:Vertex 上的 Gemini 家族。
func VertexDefaultModelIDs() []string {
	return []string{
		"gemini-2.5-pro",
		"gemini-2.5-flash",
		"gemini-2.0-flash",
	}
}

// VertexAccountModelIDs 返回账号对外暴露的模型列表:显式白名单优先,否则内置集合。
func VertexAccountModelIDs(account *Account) []string {
	if account == nil || !account.IsVertex() {
		return nil
	}
	cfg := account.VertexConfig()
	if len(cfg.Models) > 0 {
		return normalizeModelList(cfg.Models)
	}
	return VertexDefaultModelIDs()
}

// VertexAccountSupportsModel 判断账号能否服务指定模型。
func VertexAccountSupportsModel(account *Account, model string) bool {
	model = strings.TrimSpace(model)
	if model == "" || account == nil || !account.IsVertex() {
		return false
	}
	for _, candidate := range VertexAccountModelIDs(account) {
		if strings.EqualFold(strings.TrimSpace(candidate), model) {
			return true
		}
	}
	return false
}

// ApplyVertexAccountRow 把编辑或换票后的行同步到内存态账号。
func (s *Store) ApplyVertexAccountRow(row *database.AccountRow) bool {
	if s == nil || row == nil {
		return false
	}
	acc := s.FindByID(row.ID)
	if acc == nil {
		return false
	}
	acc.mu.Lock()
	if !acc.isVertexLocked() {
		acc.mu.Unlock()
		return false
	}
	acc.Vertex = VertexCredentialFromRow(row)
	acc.Models = normalizeModelList(row.GetCredentialStringSlice("models"))
	acc.ModelMapping = strings.TrimSpace(row.GetCredential("model_mapping"))
	acc.CustomHeaders = row.GetCredentialStringMap("custom_headers")
	acc.BaseURL = strings.TrimRight(strings.TrimSpace(row.GetCredential("base_url")), "/")
	acc.ProxyURL = strings.TrimSpace(row.ProxyURL)
	acc.Email = strings.TrimSpace(row.GetCredential("email"))
	if acc.Email == "" {
		acc.Email = acc.Vertex.ClientEmail
	}
	if apiKey := strings.TrimSpace(row.GetCredential("api_key")); apiKey != "" {
		acc.APIKey = apiKey
	}
	acc.mu.Unlock()
	s.rebuildFastScheduler()
	return true
}
