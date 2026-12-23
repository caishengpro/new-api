package auth

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNormalizeBedrockRegion(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", BedrockDefaultRegion},
		{"  US-WEST-2 ", "us-west-2"},
		{"eu-central-1", "eu-central-1"},
	}
	for _, tc := range tests {
		if got := NormalizeBedrockRegion(tc.in); got != tc.want {
			t.Fatalf("NormalizeBedrockRegion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBedrockRuntimeURL(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		region  string
		modelID string
		action  string
		want    string
	}{
		{
			name: "默认区域主机", region: "us-east-1", modelID: "anthropic.claude-v2", action: "invoke",
			want: "https://us-east-1-bedrock-runtime.amazonaws.com/model/anthropic.claude-v2/invoke",
		},
		{
			name: "中国区域名后缀", region: "cn-north-1", modelID: "m", action: "converse",
			want: "https://cn-north-1-bedrock-runtime.amazonaws.com.cn/model/m/converse",
		},
		{
			name: "空区域回落到默认", region: "", modelID: "m", action: "converse",
			want: "https://us-east-1-bedrock-runtime.amazonaws.com/model/m/converse",
		},
		{
			name: "自定义 base_url 保留路径前缀", baseURL: "https://gateway.example.com/aws/", region: "us-east-1", modelID: "m", action: "invoke",
			want: "https://gateway.example.com/aws/model/m/invoke",
		},
		{
			name: "无模型只返回基址", region: "us-east-1", want: "https://us-east-1-bedrock-runtime.amazonaws.com",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := BedrockRuntimeURL(tc.baseURL, tc.region, tc.modelID, tc.action); got != tc.want {
				t.Fatalf("BedrockRuntimeURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBedrockConverseAndInvokeURL(t *testing.T) {
	if got, want := BedrockConverseURL("", "us-east-1", "m", true), "https://us-east-1-bedrock-runtime.amazonaws.com/model/m/converse-stream"; got != want {
		t.Fatalf("BedrockConverseURL() = %q, want %q", got, want)
	}
	if got, want := BedrockAnthropicInvokeURL("", "us-east-1", "m", true), "https://us-east-1-bedrock-runtime.amazonaws.com/model/m/invoke-with-response-stream"; got != want {
		t.Fatalf("BedrockAnthropicInvokeURL() = %q, want %q", got, want)
	}
}

func TestBedrockSignRequest(t *testing.T) {
	payload := []byte(`{"messages":[]}`)
	req, err := http.NewRequest(http.MethodPost, "https://us-east-1-bedrock-runtime.amazonaws.com/model/m/invoke", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	cred := BedrockCredential{AccessKeyID: "AKIDEXAMPLE", SecretKey: "secret", SessionToken: "session"}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	if err := SignBedrockRequest(context.Background(), req, cred, "us-east-1", payload, now); err != nil {
		t.Fatal(err)
	}
	authorization := req.Header.Get("Authorization")
	if !strings.HasPrefix(authorization, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
		t.Fatalf("unexpected Authorization header: %q", authorization)
	}
	if !strings.Contains(authorization, "/us-east-1/bedrock/aws4_request") {
		t.Fatalf("credential scope missing region/service: %q", authorization)
	}
	if !strings.Contains(authorization, "Signature=") || !strings.Contains(authorization, "SignedHeaders=") {
		t.Fatalf("Authorization header incomplete: %q", authorization)
	}
	if got := req.Header.Get("X-Amz-Date"); got != "20261223T100000Z" {
		t.Fatalf("X-Amz-Date = %q", got)
	}
	if got := req.Header.Get("X-Amz-Security-Token"); got != "session" {
		t.Fatalf("X-Amz-Security-Token = %q", got)
	}
}

func TestBedrockSignRequestRequiresKeys(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := SignBedrockRequest(context.Background(), req, BedrockCredential{AccessKeyID: "only-id"}, "us-east-1", nil, time.Now()); err == nil {
		t.Fatal("expected an error when the secret access key is missing")
	}
}
