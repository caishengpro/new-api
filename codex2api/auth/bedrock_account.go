package auth

// AWS Bedrock 账号在账号池中的运行时接线。
//
// 与 Vertex 一样,凭据本身不是现成的 Bearer 令牌:网关必须对每个请求做 SigV4
// 签名(AWS4-HMAC-SHA256),签名材料是 Access Key ID / Secret Access Key,以及
// 可选的一次性 Session Token(临时凭据)。因此 Bedrock 账号既不是纯 API Key,
// 也没有可刷新的 RT。
//
// 同时支持 Bedrock API Key(以 Authorization: Bearer 直接鉴权,无需签名)这一
// 新形态:AWS 的 API Key 是长期令牌,直接复用通用 api_key 凭据键,自动享有静态
// 加密与列表脱敏。
//
// Secret Access Key 与 Session Token 落在 bedrock_ 前缀键上,并已登记进
// database.credential_crypto 的加密名单,不会以明文出现在数据库或列表里。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/codex2api/database"
)

// UpstreamBedrock 是 AWS Bedrock 账号的 upstream_type 判别值。
const UpstreamBedrock = "bedrock"

// Bedrock 专有凭据键。
const (
	BedrockAuthKindCredentialKey     = "bedrock_auth_kind"
	BedrockRegionCredentialKey       = "bedrock_region"
	BedrockAccessKeyIDCredentialKey  = "bedrock_access_key_id"
	BedrockSecretKeyCredentialKey    = "bedrock_secret_access_key"
	BedrockSessionTokenCredentialKey = "bedrock_session_token"
	BedrockDefaultRegion             = "us-east-1"
	bedrockRuntimeServiceName        = "bedrock"
	bedrockRuntimeHostTemplate       = "%s-bedrock-runtime.%s"
)

const (
	// BedrockAuthKindAccessKey 是 IAM Access Key / Secret / 可选 Session Token 形态。
	BedrockAuthKindAccessKey = "access_key"
	// BedrockAuthKindAPIKey 是 Bedrock API Key 形态(直接 Bearer 鉴权)。
	BedrockAuthKindAPIKey = "api_key"
)

// BedrockCredential 是 Bedrock 账号的凭据投影。
type BedrockCredential struct {
	AuthKind     string
	Region       string
	AccessKeyID  string
	SecretKey    string
	SessionToken string
}

// Identity 是凭据的对外指纹来源:换密钥即换身份。
func (c BedrockCredential) Identity() string {
	return strings.Join([]string{c.AccessKeyID, c.SessionToken, c.SecretKey}, "\x00")
}

// Fingerprint 是对外展示用的短指纹(不泄露密钥内容)。
func (c BedrockCredential) Fingerprint() string {
	sum := sha256.Sum256([]byte(c.Identity()))
	return fmt.Sprintf("%x", sum[:6])
}

// HasStaticKey 判断是否具备可签名的 Access Key 凭据。
func (c BedrockCredential) HasStaticKey() bool {
	return strings.TrimSpace(c.AccessKeyID) != "" && strings.TrimSpace(c.SecretKey) != ""
}

// NormalizeBedrockRegion 归一化区域;Bedrock 没有 global 端点,空值走 us-east-1。
func NormalizeBedrockRegion(raw string) string {
	region := strings.ToLower(strings.TrimSpace(raw))
	if region == "" {
		return BedrockDefaultRegion
	}
	return region
}

// IsBedrockChinaRegion 判断是否为中国区(端点域名后缀不同)。
func IsBedrockChinaRegion(region string) bool {
	region = NormalizeBedrockRegion(region)
	return strings.HasPrefix(region, "cn-")
}

// BedrockRuntimeURL 返回 bedrock-runtime 的模型端点。
// action 取值: invoke / invoke-with-response-stream / converse / converse-stream。
func BedrockRuntimeURL(baseURL, region, modelID, action string) string {
	region = NormalizeBedrockRegion(region)
	modelID = strings.TrimSpace(modelID)
	action = strings.TrimSpace(action)
	if action == "" {
		action = "invoke"
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		// 中国区是 .com.cn 后缀,其余区域是 .com。
		suffix := "amazonaws.com"
		if IsBedrockChinaRegion(region) {
			suffix = "amazonaws.com.cn"
		}
		base = "https://" + fmt.Sprintf(bedrockRuntimeHostTemplate, region, suffix)
	}
	if modelID == "" {
		return base
	}
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/model/" + modelID + "/" + action
	return u.String()
}

// BedrockConverseURL 是跨模型统一协议(Converse)端点。
func BedrockConverseURL(baseURL, region, modelID string, stream bool) string {
	action := "converse"
	if stream {
		action = "converse-stream"
	}
	return BedrockRuntimeURL(baseURL, region, modelID, action)
}

// BedrockAnthropicInvokeURL 是 Claude 在 Bedrock 上的原生 Messages 端点。
func BedrockAnthropicInvokeURL(baseURL, region, modelID string, stream bool) string {
	action := "invoke"
	if stream {
		action = "invoke-with-response-stream"
	}
	return BedrockRuntimeURL(baseURL, region, modelID, action)
}

// BedrockServiceName 返回签名使用的 service 名。
func BedrockServiceName() string { return bedrockRuntimeServiceName }

// BedrockCredentialFromRow 从数据库行投影 Bedrock 凭据。
func BedrockCredentialFromRow(row *database.AccountRow) BedrockCredential {
	if row == nil {
		return BedrockCredential{Region: BedrockDefaultRegion}
	}
	get := func(key string) string { return strings.TrimSpace(row.GetCredential(key)) }
	cred := BedrockCredential{
		AuthKind:     get(BedrockAuthKindCredentialKey),
		Region:       NormalizeBedrockRegion(get(BedrockRegionCredentialKey)),
		AccessKeyID:  get(BedrockAccessKeyIDCredentialKey),
		SecretKey:    get(BedrockSecretKeyCredentialKey),
		SessionToken: get(BedrockSessionTokenCredentialKey),
	}
	if cred.AuthKind == "" {
		if cred.HasStaticKey() {
			cred.AuthKind = BedrockAuthKindAccessKey
		} else if get("api_key") != "" {
			cred.AuthKind = BedrockAuthKindAPIKey
		}
	}
	return cred
}

// applyBedrockRowLocked 在装载时填充 Bedrock 专有字段。调用方持有 a.mu。
func (a *Account) applyBedrockRowLocked(row *database.AccountRow) {
	a.Bedrock = BedrockCredentialFromRow(row)
	a.Email = strings.TrimSpace(row.GetCredential("email"))
	if a.Email == "" {
		a.Email = a.Bedrock.AccessKeyID
	}
	if a.PlanType == "" {
		a.PlanType = "bedrock"
	}
	if a.Status != StatusError {
		a.HealthTier = HealthTierHealthy
	}
}

func (a *Account) isBedrockLocked() bool {
	if a == nil || !strings.EqualFold(strings.TrimSpace(a.UpstreamType), UpstreamBedrock) {
		return false
	}
	if a.Bedrock.AuthKind == BedrockAuthKindAPIKey {
		return strings.TrimSpace(a.APIKey) != ""
	}
	return a.Bedrock.HasStaticKey()
}

// IsBedrock 判断账号是否为 AWS Bedrock 上游账号。
func (a *Account) IsBedrock() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.isBedrockLocked()
}

// BedrockIsAPIKey 判断账号是否走 Bedrock API Key 形态。
func (a *Account) BedrockIsAPIKey() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.isBedrockLocked() && a.Bedrock.AuthKind == BedrockAuthKindAPIKey
}

// BedrockAccountConfig 是线程安全的 Bedrock 配置快照。
type BedrockAccountConfig struct {
	Credential    BedrockCredential
	APIKey        string
	Region        string
	BaseURL       string
	ProxyURL      string
	Models        []string
	CustomHeaders map[string]string
}

// BedrockConfig 返回线程安全的 Bedrock 配置快照。
func (a *Account) BedrockConfig() BedrockAccountConfig {
	if a == nil {
		return BedrockAccountConfig{}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return BedrockAccountConfig{
		Credential:    a.Bedrock,
		APIKey:        strings.TrimSpace(a.APIKey),
		Region:        NormalizeBedrockRegion(a.Bedrock.Region),
		BaseURL:       strings.TrimRight(strings.TrimSpace(a.BaseURL), "/"),
		ProxyURL:      strings.TrimSpace(a.ProxyURL),
		Models:        cloneStringSlice(a.Models),
		CustomHeaders: cloneStringMap(a.CustomHeaders),
	}
}

// BedrockDefaultModelIDs 是未同步目录时的保守模型集合:Bedrock 上的 Claude 与 Nova。
func BedrockDefaultModelIDs() []string {
	return []string{
		"anthropic.claude-sonnet-4-5-20250929-v1:0",
		"anthropic.claude-haiku-4-5-20251001-v1:0",
		"amazon.nova-pro-v1:0",
	}
}

// BedrockAccountModelIDs 返回账号对外暴露的模型列表。
func BedrockAccountModelIDs(account *Account) []string {
	if account == nil || !account.IsBedrock() {
		return nil
	}
	cfg := account.BedrockConfig()
	if len(cfg.Models) > 0 {
		return normalizeModelList(cfg.Models)
	}
	return BedrockDefaultModelIDs()
}

// BedrockAccountSupportsModel 判断账号能否服务指定模型。
func BedrockAccountSupportsModel(account *Account, model string) bool {
	model = strings.TrimSpace(model)
	if model == "" || account == nil || !account.IsBedrock() {
		return false
	}
	for _, candidate := range BedrockAccountModelIDs(account) {
		if strings.EqualFold(strings.TrimSpace(candidate), model) {
			return true
		}
	}
	return false
}

// BedrockCredentials 把账号凭据投影成 SDK 的凭证结构。
func (c BedrockCredential) Credentials() aws.Credentials {
	return aws.Credentials{
		AccessKeyID:     c.AccessKeyID,
		SecretAccessKey: c.SecretKey,
		SessionToken:    c.SessionToken,
	}
}

// SignBedrockRequest 对已构造好的请求做 SigV4 签名。
// payload 是即将发送的请求体原文:签名必须覆盖真实载荷,否则 Bedrock 直接 403。
func SignBedrockRequest(ctx context.Context, req *http.Request, cred BedrockCredential, region string, payload []byte, now time.Time) error {
	if req == nil {
		return fmt.Errorf("请求为空")
	}
	if !cred.HasStaticKey() {
		return fmt.Errorf("缺少 Access Key / Secret Access Key")
	}
	if now.IsZero() {
		now = time.Now()
	}
	digest := sha256.Sum256(payload)
	payloadHash := hex.EncodeToString(digest[:])
	signer := v4.NewSigner()
	return signer.SignHTTP(ctx, cred.Credentials(), req, payloadHash, bedrockRuntimeServiceName, NormalizeBedrockRegion(region), now)
}

// ApplyBedrockAccountRow 把编辑后的行同步到内存态账号。
func (s *Store) ApplyBedrockAccountRow(row *database.AccountRow) bool {
	if s == nil || row == nil {
		return false
	}
	acc := s.FindByID(row.ID)
	if acc == nil {
		return false
	}
	acc.mu.Lock()
	if !acc.isBedrockLocked() {
		acc.mu.Unlock()
		return false
	}
	acc.Bedrock = BedrockCredentialFromRow(row)
	acc.Models = normalizeModelList(row.GetCredentialStringSlice("models"))
	acc.ModelMapping = strings.TrimSpace(row.GetCredential("model_mapping"))
	acc.CustomHeaders = row.GetCredentialStringMap("custom_headers")
	acc.BaseURL = strings.TrimRight(strings.TrimSpace(row.GetCredential("base_url")), "/")
	acc.ProxyURL = strings.TrimSpace(row.ProxyURL)
	acc.Email = strings.TrimSpace(row.GetCredential("email"))
	if apiKey := strings.TrimSpace(row.GetCredential("api_key")); apiKey != "" {
		acc.APIKey = apiKey
	}
	acc.mu.Unlock()
	s.rebuildFastScheduler()
	return true
}
