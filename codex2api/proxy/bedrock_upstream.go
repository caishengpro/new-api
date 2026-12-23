package proxy

// AWS Bedrock 上游适配器。
//
// 与其它 relay 渠道一样,下游始终是 Responses 语义。Bedrock 侧有两套原生协议:
//
//   - Claude 家族:bedrock-runtime 的 /model/{modelId}/invoke 与
//     invoke-with-response-stream,请求体是 Anthropic Messages,流式响应是 AWS
//     event-stream 里嵌着 base64 的 Anthropic 事件。
//   - 其余模型(Nova / Llama / Mistral ...):统一的 Converse 协议
//     (/converse 与 /converse-stream),自带跨厂商的 messages 信封。
//
// 鉴权分两种形态:IAM Access Key(每请求 Secret 现签 SigV4)与 Bedrock API Key
// (直接 Bearer)。签名必须覆盖最终请求体,因此请求体在签名前就已完全确定。

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/codex2api/auth"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	// bedrockAnthropicVersion 是 Claude-on-Bedrock 要求的协议版本头。
	bedrockAnthropicVersion = "bedrock-2023-05-31"
	// bedrockDefaultMaxOutput 是未指定 max token 时的上限。
	bedrockDefaultMaxOutput = 8192
)

// BedrockUpstreamRoute 描述一次 Bedrock 请求的解析结果。
type BedrockUpstreamRoute struct {
	Model string
	// Family 是协议族:claude 走 Messages invoke,其余走 Converse。
	Family   string
	Endpoint string
	Stream   bool
}

const (
	bedrockFamilyClaude   = "claude"
	bedrockFamilyConverse = "converse"
)

// bedrockFamilyForModel 判断模型用哪套原生协议。
func bedrockFamilyForModel(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(lower, "anthropic.") || strings.Contains(lower, "claude") {
		return bedrockFamilyClaude
	}
	return bedrockFamilyConverse
}

// bedrockEscapeModelID 转义模型 ID。Bedrock 的 modelId 是 URL 路径段:
// 推理配置与模型版本用的是 ':' 和 '.',ARN 形态还带 '/'。
func bedrockEscapeModelID(modelID string) string {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return ""
	}
	if !strings.Contains(modelID, "/") {
		return modelID
	}
	return strings.ReplaceAll(modelID, "/", "%2F")
}

// ResolveBedrockUpstreamRoute 解析上游端点。
func ResolveBedrockUpstreamRoute(account *auth.Account, model string, stream bool) BedrockUpstreamRoute {
	cfg := account.BedrockConfig()
	wireModel := strings.TrimSpace(model)
	if mapped, ok := resolveAccountModelMapping(account, wireModel); ok && strings.TrimSpace(mapped) != "" {
		wireModel = strings.TrimSpace(mapped)
	}
	family := bedrockFamilyForModel(wireModel)
	route := BedrockUpstreamRoute{Model: wireModel, Family: family, Stream: stream}
	escaped := bedrockEscapeModelID(wireModel)
	if family == bedrockFamilyClaude {
		route.Endpoint = auth.BedrockAnthropicInvokeURL(cfg.BaseURL, cfg.Region, escaped, stream)
		return route
	}
	route.Endpoint = auth.BedrockConverseURL(cfg.BaseURL, cfg.Region, escaped, stream)
	return route
}

// bedrockMessagesRequest 把规范 Responses 请求体转成 Anthropic Messages 请求体。
// Bedrock 从 URL 取模型,请求体里的 model 字段必须去掉(invoke 会拒绝多余字段)。
func bedrockMessagesRequest(canonical []byte) ([]byte, error) {
	out, err := convertResponsesToMessagesRequest(canonical)
	if err != nil {
		return nil, err
	}
	out, err = sjson.DeleteBytes(out, "model")
	if err != nil {
		return nil, err
	}
	// invoke 的流式由端点决定,body 里不能带 stream 标记。
	out, _ = sjson.DeleteBytes(out, "stream")
	return out, nil
}

// bedrockConverseRequest 把规范 Responses 请求体转成 Converse 请求体
// (messages / system / inferenceConfig / toolConfig)。
func bedrockConverseRequest(canonical []byte) (map[string]any, error) {
	var in map[string]any
	if err := json.Unmarshal(canonical, &in); err != nil {
		return nil, fmt.Errorf("decode Responses request: %w", err)
	}
	messages := make([]any, 0)
	system := make([]any, 0)
	appendMessage := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if len(messages) > 0 {
			if last, ok := messages[len(messages)-1].(map[string]any); ok && last["role"] == role {
				if existing, ok := last["content"].([]any); ok {
					last["content"] = append(existing, blocks...)
					return
				}
			}
		}
		messages = append(messages, map[string]any{"role": role, "content": blocks})
	}
	switch input := in["input"].(type) {
	case string:
		if strings.TrimSpace(input) != "" {
			appendMessage("user", []any{map[string]any{"text": input}})
		}
	case []any:
		for _, item := range input {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch lowerStringField(m, "type") {
			case "", "message":
				role := strings.ToLower(strings.TrimSpace(firstAntigravityString(m, "role")))
				parts, err := responseItemParts(m["content"], role == "user" || role == "")
				if err != nil {
					return nil, err
				}
				blocks := make([]any, 0, len(parts))
				for _, part := range parts {
					pm, ok := part.(map[string]any)
					if !ok {
						continue
					}
					if text, ok := pm["text"].(string); ok && strings.TrimSpace(text) != "" {
						blocks = append(blocks, map[string]any{"text": text})
					}
				}
				switch role {
				case "assistant":
					appendMessage("assistant", blocks)
				case "system", "developer":
					system = append(system, blocks...)
				default:
					appendMessage("user", blocks)
				}
			}
		}
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("Bedrock 请求没有可用的输入内容")
	}
	request := map[string]any{"messages": messages}
	if len(system) > 0 {
		request["system"] = system
	}
	inference := map[string]any{"maxTokens": bedrockDefaultMaxOutput}
	if n, ok := in["max_output_tokens"].(float64); ok && int(n) > 0 {
		inference["maxTokens"] = int(n)
	}
	if t, ok := in["temperature"].(float64); ok {
		inference["temperature"] = t
	}
	if p, ok := in["top_p"].(float64); ok {
		inference["topP"] = p
	}
	request["inferenceConfig"] = inference
	if instructions, ok := in["instructions"].(string); ok && strings.TrimSpace(instructions) != "" {
		request["system"] = append([]any{map[string]any{"text": instructions}}, system...)
	}
	return request, nil
}

// applyBedrockRequestHeaders 写入 Bedrock 所需头。网关拥有鉴权头,最后写入。
func applyBedrockRequestHeaders(req *http.Request, cfg auth.BedrockAccountConfig, incoming http.Header, family string, stream bool) {
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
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
	req.Header.Del("X-Amz-Date")
	req.Header.Del("X-Amz-Content-Sha256")
	req.Header.Del("X-Amz-Security-Token")
	if family == bedrockFamilyClaude {
		req.Header.Set("anthropic-version", bedrockAnthropicVersion)
	}
}

// ExecuteBedrockProtocolRequest 是 Bedrock 渠道统一执行入口。
func ExecuteBedrockProtocolRequest(ctx context.Context, account *auth.Account, inbound GrokProtocol, inboundBody, responsesBody []byte, proxyOverride string, headers http.Header) (*http.Response, error) {
	resetUpstreamAttemptTrace(ctx)
	if ctx == nil {
		ctx = context.Background()
	}
	if account == nil || !account.IsBedrock() {
		return nil, ErrNoAvailableAccount()
	}
	cfg := account.BedrockConfig()
	canonical, err := canonicalGrokResponsesBody(inbound, inboundBody, responsesBody)
	if err != nil {
		return nil, ErrBadRequest("Bedrock 请求转换失败: " + err.Error())
	}
	model := strings.TrimSpace(gjson.GetBytes(canonical, "model").String())
	if model == "" {
		model = strings.TrimSpace(gjson.GetBytes(inboundBody, "model").String())
	}
	if model == "" {
		return nil, ErrBadRequest("请求缺少 model")
	}
	stream := grokProtocolBodyStream(canonical)
	route := ResolveBedrockUpstreamRoute(account, model, stream)
	if route.Endpoint == "" {
		return nil, ErrNoAvailableAccount()
	}

	var outbound []byte
	if route.Family == bedrockFamilyClaude {
		outbound, err = bedrockMessagesRequest(canonical)
	} else {
		var converse map[string]any
		converse, err = bedrockConverseRequest(canonical)
		if err == nil {
			outbound, err = json.Marshal(converse)
		}
	}
	if err != nil {
		return nil, ErrBadRequest("Bedrock 请求体构造失败: " + err.Error())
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
		return nil, ErrInternalError("创建 Bedrock 上游请求失败", err)
	}
	applyBedrockRequestHeaders(req, cfg, headers, route.Family, stream)
	applyUpstreamHeaderOverrides(req)

	if cfg.Credential.AuthKind == auth.BedrockAuthKindAPIKey || !cfg.Credential.HasStaticKey() {
		if strings.TrimSpace(cfg.APIKey) == "" {
			return nil, ErrUpstream(http.StatusUnauthorized, "Bedrock 鉴权失败", fmt.Errorf("缺少 API Key 或 Access Key"))
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	} else if signErr := auth.SignBedrockRequest(ctx, req, cfg.Credential, cfg.Region, outbound, time.Now()); signErr != nil {
		return nil, ErrUpstream(http.StatusUnauthorized, "Bedrock 签名失败", signErr)
	}

	resp, doErr := doTracedUpstreamRequest(getPooledClient(account, proxyURL), req, account, proxyURL)
	if doErr != nil {
		if shouldRecyclePooledClient(doErr) {
			recyclePooledClient(account, proxyURL)
		}
		return nil, ErrUpstream(0, "请求 Bedrock 上游失败", doErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, nil
	}
	bedrockAdaptResponse(resp, route)
	return resp, nil
}

// bedrockAdaptResponse 把上游原生响应投影成下游期望的 Responses 形状。
func bedrockAdaptResponse(resp *http.Response, route BedrockUpstreamRoute) {
	if resp == nil || resp.Body == nil {
		return
	}
	if route.Family == bedrockFamilyConverse {
		bedrockAdaptConverseResponse(resp, route)
		return
	}
	if route.Stream {
		// event-stream → base64 Anthropic 事件 → SSE → Responses SSE。
		source := newBedrockEventStreamReader(resp.Body, bedrockChunkBytes)
		resp.Body = newMessagesToResponsesReader(io.NopCloser(sseFromEvents(source)), route.Model)
	} else {
		converted, err := bedrockMessagesJSONToResponses(resp.Body, route.Model)
		if err != nil {
			return
		}
		resp.Body = converted
	}
	resp.Header.Set("Content-Type", "application/json")
	if route.Stream {
		resp.Header.Set("Content-Type", "text/event-stream")
	}
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
}

// bedrockChunkBytes 从 event-stream 帧里取出行载荷:Claude 的帧是
// {"bytes": "<base64 Anthropic 事件>"}。
func bedrockChunkBytes(payload []byte) ([]byte, bool) {
	raw := strings.TrimSpace(gjson.GetBytes(payload, "bytes").String())
	if raw == "" {
		return nil, false
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, false
	}
	return decoded, true
}

// newBedrockEventStreamReader 把 AWS event-stream 帧解成事件序列,
// extract 负责从帧载荷里取出真正的业务事件 JSON。
func newBedrockEventStreamReader(source io.ReadCloser, extract func([]byte) ([]byte, bool)) *bedrockEventReader {
	return &bedrockEventReader{source: source, frames: newKiroFrameReader(source), extract: extract}
}

type bedrockEvent struct {
	Type string
	Data []byte
}

type bedrockEventReader struct {
	source  io.ReadCloser
	frames  *kiroFrameReader
	extract func([]byte) ([]byte, bool)
	queue   []bedrockEvent
	err     error
}

// Next 返回下一个业务事件;流结束时返回 io.EOF。
func (r *bedrockEventReader) Next() (bedrockEvent, error) {
	for len(r.queue) == 0 {
		if r.err != nil {
			return bedrockEvent{}, r.err
		}
		frame, err := r.frames.Next()
		if err != nil {
			r.err = err
			continue
		}
		switch frame.MessageType {
		case "exception", "error":
			message := strings.TrimSpace(string(frame.Payload))
			if message == "" {
				message = frame.ExceptionType
			}
			r.err = fmt.Errorf("Bedrock 上游错误: %s", message)
			continue
		}
		if frame.EventType == "error" {
			r.err = fmt.Errorf("Bedrock 上游错误: %s", strings.TrimSpace(string(frame.Payload)))
			continue
		}
		data, ok := r.extract(frame.Payload)
		if !ok || len(data) == 0 {
			continue
		}
		eventType := strings.TrimSpace(gjson.GetBytes(data, "type").String())
		// Converse 事件把类型放在帧头上,载荷里没有 type 字段。
		if eventType == "" {
			eventType = frame.EventType
		}
		r.queue = append(r.queue, bedrockEvent{Type: eventType, Data: data})
	}
	event := r.queue[0]
	r.queue = r.queue[1:]
	return event, nil
}

func (r *bedrockEventReader) Close() error { return r.source.Close() }

// sseFromEvents 把事件序列重新编码成 Anthropic SSE 文本,好复用既有的
// Messages → Responses 投影器。
func sseFromEvents(reader *bedrockEventReader) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		for {
			event, err := reader.Next()
			if err != nil {
				if err != io.EOF {
					_ = pw.CloseWithError(err)
				}
				return
			}
			if _, err := fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", event.Type, event.Data); err != nil {
				return
			}
		}
	}()
	return pr
}

// bedrockMessagesJSONToResponses 把一次性的 Messages JSON 响应投影成 Responses JSON。
func bedrockMessagesJSONToResponses(body io.ReadCloser, model string) (io.ReadCloser, error) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxUpstreamResponseBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUpstreamResponseBodyBytes || !gjson.ValidBytes(data) {
		return nil, fmt.Errorf("invalid or oversized upstream Messages response")
	}
	root := gjson.ParseBytes(data)
	output := make([]any, 0, 2)
	message := map[string]any{"id": "msg_" + shortID(), "type": "message", "role": "assistant", "status": "completed", "content": []any{}}
	content := make([]any, 0, 2)
	root.Get("content").ForEach(func(_, block gjson.Result) bool {
		switch block.Get("type").String() {
		case "text":
			content = append(content, map[string]any{"type": "output_text", "text": block.Get("text").String(), "annotations": []any{}})
		case "thinking":
			output = append(output, map[string]any{
				"id": "rs_" + shortID(), "type": "reasoning", "status": "completed",
				"summary": []any{map[string]any{"type": "summary_text", "text": block.Get("thinking").String()}},
			})
		case "tool_use":
			args := strings.TrimSpace(block.Get("input").Raw)
			if args == "" {
				args = "{}"
			}
			output = append(output, map[string]any{
				"id": "fc_" + shortID(), "type": "function_call", "status": "completed",
				"call_id": block.Get("id").String(), "name": block.Get("name").String(), "arguments": args,
			})
		}
		return true
	})
	message["content"] = content
	output = append([]any{message}, output...)
	inputTokens := root.Get("usage.input_tokens").Int()
	outputTokens := root.Get("usage.output_tokens").Int()
	response := map[string]any{
		"id": "resp_" + shortID(), "object": "response", "created_at": time.Now().Unix(),
		"status": "completed", "model": model, "output": output,
		"usage": map[string]any{
			"input_tokens": inputTokens, "output_tokens": outputTokens, "total_tokens": inputTokens + outputTokens,
			"input_tokens_details": map[string]any{"cached_tokens": root.Get("usage.cache_read_input_tokens").Int()},
		},
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(encoded)), nil
}

// shortID 生成 12 位十六进制随机短 ID(事件/条目标识)。
func shortID() string {
	var buf [6]byte
	_, _ = randRead(buf[:])
	return fmt.Sprintf("%x", buf[:])
}

// bedrockAdaptConverseResponse 处理 Converse 响应。
func bedrockAdaptConverseResponse(resp *http.Response, route BedrockUpstreamRoute) {
	if route.Stream {
		reader := newBedrockEventStreamReader(resp.Body, func(payload []byte) ([]byte, bool) { return payload, true })
		resp.Body = newConverseToResponsesReader(reader, route.Model)
		resp.Header.Set("Content-Type", "text/event-stream")
	} else {
		converted, err := bedrockConverseJSONToResponses(resp.Body, route.Model)
		if err != nil {
			return
		}
		resp.Body = converted
		resp.Header.Set("Content-Type", "application/json")
	}
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
}

// bedrockConverseJSONToResponses 把一次性的 Converse JSON 响应投影成 Responses JSON。
func bedrockConverseJSONToResponses(body io.ReadCloser, model string) (io.ReadCloser, error) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxUpstreamResponseBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUpstreamResponseBodyBytes || !gjson.ValidBytes(data) {
		return nil, fmt.Errorf("invalid or oversized upstream Converse response")
	}
	root := gjson.ParseBytes(data)
	content := make([]any, 0, 2)
	root.Get("output.message.content").ForEach(func(_, block gjson.Result) bool {
		if text := block.Get("text").String(); text != "" {
			content = append(content, map[string]any{"type": "output_text", "text": text, "annotations": []any{}})
		}
		return true
	})
	inputTokens := root.Get("usage.inputTokens").Int()
	outputTokens := root.Get("usage.outputTokens").Int()
	response := map[string]any{
		"id": "resp_" + shortID(), "object": "response", "created_at": time.Now().Unix(),
		"status": "completed", "model": model,
		"output": []any{map[string]any{
			"id": "msg_" + shortID(), "type": "message", "role": "assistant", "status": "completed", "content": content,
		}},
		"usage": map[string]any{
			"input_tokens": inputTokens, "output_tokens": outputTokens, "total_tokens": inputTokens + outputTokens,
			"input_tokens_details": map[string]any{"cached_tokens": root.Get("usage.cacheReadInputTokens").Int()},
		},
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(encoded)), nil
}

// newConverseToResponsesReader 把 Converse 流式事件投影成 Responses SSE。
func newConverseToResponsesReader(source *bedrockEventReader, model string) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		responseID := "resp_" + shortID()
		itemID := "msg_" + shortID()
		createdAt := time.Now().Unix()
		_, _ = fmt.Fprintf(pw, "event: response.created\ndata: %s\n\n", bedrockEventJSON(map[string]any{
			"type": "response.created", "response": map[string]any{
				"id": responseID, "object": "response", "created_at": createdAt, "status": "in_progress", "model": model, "output": []any{},
			},
		}))
		var text strings.Builder
		inputTokens, outputTokens := int64(0), int64(0)
		for {
			event, err := source.Next()
			if err != nil {
				if err != io.EOF {
					_, _ = fmt.Fprintf(pw, "event: response.failed\ndata: %s\n\n", bedrockEventJSON(map[string]any{
						"type": "response.failed", "response": map[string]any{
							"id": responseID, "object": "response", "created_at": createdAt, "status": "failed", "model": model,
							"error": map[string]any{"code": ErrorCodeUpstreamStreamBreak, "message": err.Error()},
						},
					}))
				}
				return
			}
			switch event.Type {
			case "contentBlockDelta":
				if delta := gjson.GetBytes(event.Data, "delta.text").String(); delta != "" {
					text.WriteString(delta)
					_, _ = fmt.Fprintf(pw, "event: response.output_text.delta\ndata: %s\n\n", bedrockEventJSON(map[string]any{
						"type": "response.output_text.delta", "item_id": itemID, "output_index": 0, "delta": delta,
					}))
				}
			case "metadata":
				inputTokens = gjson.GetBytes(event.Data, "usage.inputTokens").Int()
				outputTokens = gjson.GetBytes(event.Data, "usage.outputTokens").Int()
			case "messageStop":
				_, _ = fmt.Fprintf(pw, "event: response.completed\ndata: %s\n\n", bedrockEventJSON(map[string]any{
					"type": "response.completed", "response": map[string]any{
						"id": responseID, "object": "response", "created_at": createdAt, "status": "completed", "model": model,
						"output": []any{map[string]any{
							"id": itemID, "type": "message", "role": "assistant", "status": "completed",
							"content": []any{map[string]any{"type": "output_text", "text": text.String(), "annotations": []any{}}},
						}},
						"usage": map[string]any{
							"input_tokens": inputTokens, "output_tokens": outputTokens, "total_tokens": inputTokens + outputTokens,
						},
					},
				}))
				return
			}
		}
	}()
	return pr
}

// randRead 读取随机字节;失败时保持零值(短 ID 只需唯一性,不需密码学强度)。
func randRead(buf []byte) (int, error) {
	return rand.Read(buf)
}

// bedrockEventJSON 编码事件负载;失败时返回空对象,避免把 nil 写进流。
func bedrockEventJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// BedrockConnectionTestBody 构造管理台连通性测试的最小请求体。
func BedrockConnectionTestBody(account *auth.Account, model, testContent string) (GrokProtocol, []byte) {
	prompt := auth.NormalizeTestContent(testContent)
	body := []byte(`{"model":"","input":"","max_output_tokens":16,"store":false,"stream":true}`)
	body, _ = sjson.SetBytes(body, "model", strings.TrimSpace(model))
	body, _ = sjson.SetBytes(body, "input", prompt)
	_ = account
	return GrokProtocolResponses, body
}

func bedrockRetryAfter(resp *http.Response, now time.Time) time.Duration {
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

func bedrockErrorMessage(body []byte, statusCode int) string {
	for _, path := range []string{"message", "error.message", "Message", "error"} {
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
	return fmt.Sprintf("Bedrock upstream HTTP %d", statusCode)
}

// bedrockBodyIndicatesQuota 识别 Bedrock 的配额与限流语义。
func bedrockBodyIndicatesQuota(body []byte) bool {
	lower := strings.ToLower(string(body))
	for _, marker := range []string{"throttl", "too many", "quota", "rate", "limit", "exceeded", "额度", "配额"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// bedrockBodyIndicatesExpiredCredential 识别过期/无效的 AWS 凭据。
func bedrockBodyIndicatesExpiredCredential(body []byte) bool {
	lower := strings.ToLower(string(body))
	for _, marker := range []string{"expiredtoken", "security token included in the request is expired", "invalidclienttokenid", "unrecognizedclientexception", "signaturedoesnotmatch", "invalidsignature"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// applyBedrockCooldown 按 Bedrock 的错误语义执行冷却:
// 401/403 凭据或权限、429 限流、5xx 共享容量。
func applyBedrockCooldown(store *auth.Store, account *auth.Account, statusCode int, body []byte, resp *http.Response, model string) codex429Decision {
	if store == nil || account == nil {
		return codex429Decision{}
	}
	now := time.Now()
	retryAfter := bedrockRetryAfter(resp, now)
	message := bedrockErrorMessage(body, statusCode)
	withRetry := func(fallback time.Duration) time.Duration {
		if retryAfter > fallback {
			return retryAfter
		}
		return fallback
	}
	switch statusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		reason := "unauthorized"
		fallback := 30 * time.Minute
		if bedrockBodyIndicatesQuota(body) {
			reason = "usage_limited"
			fallback = 20 * time.Minute
		}
		if bedrockBodyIndicatesExpiredCredential(body) {
			fallback = time.Hour
		}
		d := withRetry(fallback)
		store.MarkCooldownWithErrorExactDuration(account, d, reason, message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: reason, Model: model}
	case http.StatusTooManyRequests:
		reason := "rate_limited"
		if bedrockBodyIndicatesQuota(body) {
			reason = "usage_limited"
		}
		d := withRetry(time.Minute)
		store.MarkCooldownWithErrorExactDuration(account, d, reason, message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: reason, Model: model}
	case http.StatusPaymentRequired:
		d := withRetry(20 * time.Minute)
		store.MarkCooldownWithErrorExactDuration(account, d, "usage_limited", message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: "usage_limited", Model: model}
	case http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusInternalServerError:
		d := withRetry(30 * time.Second)
		store.MarkCooldownWithErrorExactDuration(account, d, "rate_limited", message)
		return codex429Decision{Cooldown: d, ResetAt: now.Add(d), Reason: "rate_limited", Model: model}
	}
	return codex429Decision{}
}

// bedrockChannelAccountFilterWithGate 是 Bedrock 渠道的选号过滤。
func bedrockChannelAccountFilterWithGate(model string, gate modelRateLimitGate) auth.AccountFilter {
	model = strings.TrimSpace(model)
	return func(account *auth.Account) bool {
		if account == nil || !account.IsBedrock() {
			return false
		}
		routedModel := model
		if mappedModel, ok := resolveAccountModelMapping(account, model); ok && mappedModel != "" {
			routedModel = mappedModel
		}
		if gate.blocks(account, routedModel) {
			return false
		}
		return auth.BedrockAccountSupportsModel(account, routedModel)
	}
}

// ApplyBedrockCooldown 供管理台连通性测试复用 Bedrock 冷却语义。
func ApplyBedrockCooldown(store *auth.Store, account *auth.Account, statusCode int, body []byte, resp *http.Response) {
	applyBedrockCooldown(store, account, statusCode, body, resp, "")
}

// bedrockSSELine 便于调试时逐行查看上游事件。
func bedrockSSELine(event bedrockEvent) string {
	return "event: " + event.Type + "\ndata: " + string(event.Data)
}

var _ = bufio.NewReader
var _ = bedrockSSELine
