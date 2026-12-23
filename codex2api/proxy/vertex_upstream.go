package proxy

// Google Vertex AI 上游适配器。
//
// 与 Antigravity 的区别:Antigravity 打的是 Google Cloud Code(OAuth / Gemini
// API Key,自有 v1internal 信封);Vertex 打的是 aiplatform.googleapis.com 的项目级
// 端点,鉴权来自 GCP Service Account(签 JWT 换 access token),请求体是公开的
// Gemini generateContent 或 Anthropic rawPredict 协议,没有信封、没有混淆。
//
// 下游始终是 Responses 语义(与其它 relay 渠道一致):Gemini 与 Claude-on-Vertex
// 的响应都会被投影回 Responses SSE / JSON。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/codex2api/auth"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	vertexPublisherGoogle    = "google"
	vertexPublisherAnthropic = "anthropic"
	// vertexAnthropicVersion 是 Claude-on-Vertex 要求的协议版本头。
	vertexAnthropicVersion = "vertex-2023-10-16"
	// vertexDefaultMaxOutput 是未指定 max_output_tokens 时给 Gemini 的上限,
	// 避免上游按最大窗口一次性占满配额。
	vertexDefaultMaxOutput = 8192
)

// VertexUpstreamRoute 描述一次 Vertex 请求的解析结果。
type VertexUpstreamRoute struct {
	Model     string
	Publisher string
	Endpoint  string
	// Native 为真表示入站协议与上游协议一致,可原样透传响应。
	Native bool
	Stream bool
}

// vertexPublisherForModel 判断模型归属的 publisher:Claude 家族在 Vertex 上
// 由 Anthropic 托管,其余(Gemini / 开源模型)走 Google publisher 端点。
func vertexPublisherForModel(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(lower, "claude") || strings.HasPrefix(lower, "anthropic") {
		return vertexPublisherAnthropic
	}
	return vertexPublisherGoogle
}

// ResolveVertexUpstreamRoute 解析上游端点。inbound 决定是否需要响应投影:
// Claude-on-Vertex 收到 Messages 入站时可以原样透传。
func ResolveVertexUpstreamRoute(account *auth.Account, model string, inbound GrokProtocol, stream bool) VertexUpstreamRoute {
	cfg := account.VertexConfig()
	wireModel := strings.TrimSpace(model)
	if mapped, ok := resolveAccountModelMapping(account, wireModel); ok && strings.TrimSpace(mapped) != "" {
		wireModel = strings.TrimSpace(mapped)
	}
	publisher := vertexPublisherForModel(wireModel)
	route := VertexUpstreamRoute{Model: wireModel, Publisher: publisher, Stream: stream}
	switch publisher {
	case vertexPublisherAnthropic:
		action := "rawPredict"
		if stream {
			action = "streamRawPredict"
		}
		route.Endpoint = auth.VertexPublisherModelURL(cfg.BaseURL, cfg.Credential.ProjectID, cfg.Region, publisher, wireModel, action)
		if stream {
			route.Endpoint += "?alt=sse"
		}
		route.Native = auth.NormalizeGrokProtocol(string(inbound)) == GrokProtocolMessages
	default:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
		}
		route.Endpoint = auth.VertexPublisherModelURL(cfg.BaseURL, cfg.Credential.ProjectID, cfg.Region, publisher, wireModel, action)
		if stream {
			route.Endpoint += "?alt=sse"
		}
	}
	return route
}

// vertexGeminiRequest 把规范 Responses 请求体转换成 Vertex Gemini
// generateContent 请求体(contents / systemInstruction / tools / generationConfig)。
func vertexGeminiRequest(raw []byte, model string) (map[string]any, error) {
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("decode Responses request: %w", err)
	}
	contents := make([]any, 0)
	addParts := func(role string, parts []any) {
		if len(parts) == 0 {
			return
		}
		if len(contents) > 0 {
			if last, ok := contents[len(contents)-1].(map[string]any); ok && last["role"] == role {
				existing, _ := last["parts"].([]any)
				last["parts"] = append(existing, parts...)
				return
			}
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	addText := func(role, text string) {
		if strings.TrimSpace(text) != "" {
			addParts(role, []any{map[string]any{"text": text}})
		}
	}

	systemParts := make([]string, 0, 2)
	if instructions, ok := in["instructions"].(string); ok && strings.TrimSpace(instructions) != "" {
		systemParts = append(systemParts, instructions)
	}

	callNames := map[string]string{}
	switch input := in["input"].(type) {
	case string:
		addText("user", input)
	case []any:
		for _, item := range input {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch lowerStringField(m, "type") {
			case "", "message":
				role := strings.ToLower(strings.TrimSpace(firstAntigravityString(m, "role")))
				if role == "" {
					role = "user"
				}
				parts, err := responseItemParts(m["content"], role == "user")
				if err != nil {
					return nil, err
				}
				switch role {
				case "assistant":
					addParts("model", parts)
				case "system", "developer":
					for _, part := range parts {
						if pm, ok := part.(map[string]any); ok {
							if text, ok := pm["text"].(string); ok && strings.TrimSpace(text) != "" {
								systemParts = append(systemParts, text)
							}
						}
					}
				default:
					addParts("user", parts)
				}
			case "function_call":
				name := firstAntigravityString(m, "name")
				callID := firstAntigravityString(m, "call_id", "id")
				if name == "" {
					continue
				}
				args, err := antigravityGeminiFunctionArguments(m["arguments"])
				if err != nil {
					return nil, err
				}
				callNames[callID] = name
				addParts("model", []any{map[string]any{"functionCall": map[string]any{"name": name, "args": args}}})
			case "function_call_output":
				callID := firstAntigravityString(m, "call_id", "id")
				name := callNames[callID]
				if name == "" {
					continue
				}
				output, images, err := antigravityFunctionOutput(m["output"])
				if err != nil {
					return nil, err
				}
				response := map[string]any{"name": name, "response": map[string]any{"result": output}}
				if len(images) > 0 {
					response["parts"] = images
				}
				addParts("user", []any{map[string]any{"functionResponse": response}})
			default:
				// reasoning / additional_tools 等 Responses 专有项在 Gemini 里没有等价物。
				continue
			}
		}
	}
	if len(contents) == 0 {
		return nil, fmt.Errorf("Vertex 请求没有可用的输入内容")
	}
	request := map[string]any{"contents": contents}
	if len(systemParts) > 0 {
		request["systemInstruction"] = map[string]any{"parts": []any{map[string]any{"text": strings.Join(systemParts, "\n\n")}}}
	}
	if tools, ok := in["tools"].([]any); ok {
		if declarations := antigravityGeminiFunctionDeclarations(tools); len(declarations) > 0 {
			request["tools"] = []any{map[string]any{"functionDeclarations": declarations}}
			callingConfig := map[string]any{"mode": antigravityGeminiToolMode(in["tool_choice"])}
			if choice, ok := in["tool_choice"].(map[string]any); ok && lowerStringField(choice, "type") == "function" {
				if name := firstAntigravityString(choice, "name"); name != "" {
					callingConfig["allowedFunctionNames"] = []any{name}
				}
			}
			request["toolConfig"] = map[string]any{"functionCallingConfig": callingConfig}
		}
	}

	generation := map[string]any{}
	if text, ok := in["text"].(map[string]any); ok {
		if structured, err := antigravityGeminiStructuredTextConfig(text); err != nil {
			return nil, err
		} else {
			for key, value := range structured {
				generation[key] = value
			}
		}
	}
	maxOutput := vertexDefaultMaxOutput
	if n, ok := in["max_output_tokens"].(float64); ok && int(n) > 0 {
		maxOutput = int(n)
	}
	generation["maxOutputTokens"] = maxOutput
	if t, ok := in["temperature"].(float64); ok {
		generation["temperature"] = t
	}
	if p, ok := in["top_p"].(float64); ok {
		generation["topP"] = p
	}
	if reasoning, ok := in["reasoning"].(map[string]any); ok {
		if effort, _ := reasoning["effort"].(string); strings.TrimSpace(effort) != "" {
			budget := vertexThinkingBudgetForEffort(effort)
			generation["thinkingConfig"] = map[string]any{"includeThoughts": true, "thinkingBudget": budget}
		}
	}
	request["generationConfig"] = generation
	_ = model
	return request, nil
}

// vertexThinkingBudgetForEffort 把 Responses 的 effort 档位映射成 Gemini 的
// 思考预算。0 表示关闭思考,负值(-1)表示交给模型动态决定。
func vertexThinkingBudgetForEffort(effort string) int {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "minimal":
		return 0
	case "low":
		return 1024
	case "medium":
		return 8192
	case "high":
		return 24576
	default:
		return -1
	}
}

// applyVertexRequestHeaders 写入 Vertex 所需头。网关拥有鉴权头,最后写入。
func applyVertexRequestHeaders(req *http.Request, cfg auth.VertexAccountConfig, bearer string, incoming http.Header, stream bool) {
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	req.Header.Set("Accept-Encoding", "gzip, br, deflate")
	for name, value := range cfg.CustomHeaders {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || strings.ContainsAny(trimmed, "\r\n") || strings.ContainsAny(value, "\r\n") {
			continue
		}
		req.Header.Set(trimmed, value)
	}
	if incoming != nil {
		if beta := strings.TrimSpace(incoming.Get("anthropic-beta")); beta != "" && !strings.ContainsAny(beta, "\r\n") {
			req.Header.Set("anthropic-beta", beta)
		}
	}
	req.Header.Del("Authorization")
	req.Header.Del("x-api-key")
	req.Header.Del("x-goog-api-key")
	if cfg.APIKey != "" && bearer == "" {
		req.Header.Set("x-goog-api-key", cfg.APIKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+bearer)
		if project := strings.TrimSpace(cfg.Credential.ProjectID); project != "" {
			req.Header.Set("x-goog-user-project", project)
		}
	}
	req.Header.Set("anthropic-version", vertexAnthropicVersion)
}

// vertexBearer 取可用令牌:API Key 形态不需要,Service Account 形态按需换票。
func vertexBearer(ctx context.Context, account *auth.Account, cfg auth.VertexAccountConfig) (string, error) {
	if cfg.Credential.AuthKind == auth.VertexAuthKindAPIKey {
		return "", nil
	}
	return account.VertexAccessToken(ctx)
}

// ExecuteVertexProtocolRequest 是 Vertex 渠道统一执行入口。
func ExecuteVertexProtocolRequest(ctx context.Context, account *auth.Account, inbound GrokProtocol, inboundBody, responsesBody []byte, proxyOverride string, headers http.Header) (*http.Response, error) {
	resetUpstreamAttemptTrace(ctx)
	if ctx == nil {
		ctx = context.Background()
	}
	if account == nil || !account.IsVertex() {
		return nil, ErrNoAvailableAccount()
	}
	cfg := account.VertexConfig()
	canonical, err := canonicalGrokResponsesBody(inbound, inboundBody, responsesBody)
	if err != nil {
		return nil, ErrBadRequest("Vertex 请求转换失败: " + err.Error())
	}
	model := strings.TrimSpace(gjson.GetBytes(canonical, "model").String())
	if model == "" {
		model = strings.TrimSpace(gjson.GetBytes(inboundBody, "model").String())
	}
	if model == "" {
		return nil, ErrBadRequest("请求缺少 model")
	}
	stream := grokProtocolBodyStream(canonical)
	route := ResolveVertexUpstreamRoute(account, model, inbound, stream)
	if route.Endpoint == "" {
		return nil, ErrNoAvailableAccount()
	}

	bearer, err := vertexBearer(ctx, account, cfg)
	if err != nil {
		return nil, ErrUpstream(http.StatusUnauthorized, "Vertex 鉴权失败", err)
	}

	var outbound []byte
	switch route.Publisher {
	case vertexPublisherAnthropic:
		if route.Native && len(inboundBody) > 0 {
			outbound, err = rewriteGrokProtocolModel(inboundBody, route.Model)
		} else {
			outbound, err = convertResponsesToMessagesRequest(canonical)
			if err == nil {
				outbound, err = rewriteGrokProtocolModel(outbound, route.Model)
			}
			// Vertex 的 rawPredict 只接受非流式体;流式由 URL 的 alt=sse 决定。
			if err == nil {
				outbound, _ = sjson.DeleteBytes(outbound, "stream")
			}
		}
	default:
		var gemini map[string]any
		gemini, err = vertexGeminiRequest(canonical, route.Model)
		if err == nil {
			outbound, err = json.Marshal(gemini)
		}
	}
	if err != nil {
		return nil, ErrBadRequest("Vertex 请求体构造失败: " + err.Error())
	}

	proxyURL := cfg.ProxyURL
	if strings.TrimSpace(proxyOverride) != "" {
		proxyURL = strings.TrimSpace(proxyOverride)
	}
	if err := ConsumeAPIKeyModelRequestQuota(ctx, model); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, route.Endpoint, bytes.NewReader(outbound))
	if err != nil {
		return nil, ErrInternalError("创建 Vertex 上游请求失败", err)
	}
	applyVertexRequestHeaders(req, cfg, bearer, headers, stream)
	applyUpstreamHeaderOverrides(req)

	resp, doErr := doTracedUpstreamRequest(getPooledClient(account, proxyURL), req, account, proxyURL)
	if doErr != nil {
		if shouldRecyclePooledClient(doErr) {
			recyclePooledClient(account, proxyURL)
		}
		return nil, ErrUpstream(0, "请求 Vertex 上游失败", doErr)
	}
	decodeGrokResponseEncoding(resp)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, nil
	}
	if route.Native {
		if resp.Header == nil {
			resp.Header = make(http.Header)
		}
		resp.Header.Set(grokNativeRouteHeader, "1")
		return resp, nil
	}
	vertexAdaptResponse(resp, route)
	return resp, nil
}

// vertexAdaptResponse 把上游原生响应投影成下游期望的 Responses 形状。
func vertexAdaptResponse(resp *http.Response, route VertexUpstreamRoute) {
	if resp == nil || resp.Body == nil {
		return
	}
	switch route.Publisher {
	case vertexPublisherAnthropic:
		if route.Stream {
			resp.Body = newMessagesToResponsesReader(resp.Body, route.Model)
			resp.Header.Set("Content-Type", "text/event-stream")
			resp.Header.Del("Content-Length")
			resp.ContentLength = -1
		}
		return
	}
	// Gemini:上游是原生 generateContent / SSE,复用 Antigravity 的 Gemini →
	// Responses 投影器(它只依赖标准 Gemini 载荷,不依赖 Cloud Code 信封)。
	if route.Stream {
		resp.Body = newAntigravitySSEResponseBodyWithThoughts(resp.Body, nil, false, route.Model)
		resp.Header.Set("Content-Type", "text/event-stream")
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
		return
	}
	converted, err := newAntigravityJSONResponseBodyAtWithThoughts(resp.Body, route.Model, time.Now().Unix(), nil, false, nil)
	if err != nil {
		return
	}
	resp.Body = converted
	resp.Header.Set("Content-Type", "application/json")
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
}

// VertexConnectionTestBody 构造管理台连通性测试的最小请求体。
func VertexConnectionTestBody(account *auth.Account, model, testContent string) (GrokProtocol, []byte) {
	prompt := auth.NormalizeTestContent(testContent)
	body := []byte(`{"model":"","input":"","max_output_tokens":16,"store":false,"stream":true}`)
	body, _ = sjson.SetBytes(body, "model", strings.TrimSpace(model))
	body, _ = sjson.SetBytes(body, "input", prompt)
	_ = account
	return GrokProtocolResponses, body
}

func vertexRetryAfter(resp *http.Response, now time.Time) time.Duration {
	if resp == nil || resp.Header == nil {
		return 0
	}
	raw := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if parsed, err := http.ParseTime(raw); err == nil && parsed.After(now) {
		return parsed.Sub(now)
	}
	return 0
}

func vertexErrorMessage(body []byte, statusCode int) string {
	for _, path := range []string{"error.message", "message", "error"} {
		if v := strings.TrimSpace(gjson.GetBytes(body, path).String()); v != "" && !strings.HasPrefix(v, "{") {
			if len(v) > 300 {
				return v[:300]
			}
			return v
		}
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed != "" {
		if len(trimmed) > 240 {
			return trimmed[:240]
		}
		return trimmed
	}
	return fmt.Sprintf("Vertex upstream HTTP %d", statusCode)
}

func vertexBodyIndicatesQuota(body []byte) bool {
	lower := strings.ToLower(string(body))
	for _, marker := range []string{"resource_exhausted", "quota", "rate limit", "rate_limit", "exceeded", "billing", "额度", "配额"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// applyVertexCooldown 按 Vertex / Google 的错误语义执行冷却:
// 401 认证失效、403 权限或配额、429 限流、5xx 共享容量。
func applyVertexCooldown(store *auth.Store, account *auth.Account, statusCode int, body []byte, resp *http.Response, model string) codex429Decision {
	if store == nil || account == nil {
		return codex429Decision{}
	}
	now := time.Now()
	retryAfter := vertexRetryAfter(resp, now)
	message := vertexErrorMessage(body, statusCode)
	withRetry := func(fallback time.Duration) time.Duration {
		if retryAfter > fallback {
			return retryAfter
		}
		return fallback
	}
	switch statusCode {
	case http.StatusUnauthorized:
		d := withRetry(30 * time.Minute)
		store.MarkCooldownWithErrorExactDuration(account, d, "unauthorized", message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: "unauthorized", Model: model}
	case http.StatusForbidden:
		reason := "unauthorized"
		fallback := 10 * time.Minute
		if vertexBodyIndicatesQuota(body) {
			reason = "usage_limited"
			fallback = 20 * time.Minute
		}
		d := withRetry(fallback)
		store.MarkCooldownWithErrorExactDuration(account, d, reason, message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: reason, Model: model}
	case http.StatusPaymentRequired:
		d := withRetry(20 * time.Minute)
		store.MarkCooldownWithErrorExactDuration(account, d, "usage_limited", message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: "usage_limited", Model: model}
	case http.StatusTooManyRequests:
		reason := "rate_limited"
		if vertexBodyIndicatesQuota(body) {
			reason = "usage_limited"
		}
		d := withRetry(time.Minute)
		store.MarkCooldownWithErrorExactDuration(account, d, reason, message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: reason, Model: model}
	case http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusInternalServerError:
		d := withRetry(30 * time.Second)
		store.MarkCooldownWithErrorExactDuration(account, d, "rate_limited", message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: "rate_limited", Model: model}
	}
	return codex429Decision{}
}

// vertexChannelAccountFilterWithGate 是 Vertex 渠道的选号过滤:账号必须是
// Vertex,且能服务(映射后的)目标模型。
func vertexChannelAccountFilterWithGate(model string, gate modelRateLimitGate) auth.AccountFilter {
	model = strings.TrimSpace(model)
	return func(account *auth.Account) bool {
		if account == nil || !account.IsVertex() {
			return false
		}
		routedModel := model
		if mappedModel, ok := resolveAccountModelMapping(account, model); ok && mappedModel != "" {
			routedModel = mappedModel
		}
		if gate.blocks(account, routedModel) {
			return false
		}
		return auth.VertexAccountSupportsModel(account, routedModel)
	}
}

// ApplyVertexCooldown 供管理台连通性测试复用 Vertex 冷却语义。
func ApplyVertexCooldown(store *auth.Store, account *auth.Account, statusCode int, body []byte, resp *http.Response) {
	applyVertexCooldown(store, account, statusCode, body, resp, "")
}
