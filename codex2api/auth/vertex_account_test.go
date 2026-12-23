package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

// testVertexServiceAccountJSON 生成一份结构与 GCP 导出文件一致的 SA JSON。
func testVertexServiceAccountJSON(t *testing.T) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	pemBlock := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	doc := map[string]any{
		"type":           "service_account",
		"project_id":     "demo-project",
		"private_key_id": "key-id-1",
		"private_key":    string(pemBlock),
		"client_email":   "svc@demo-project.iam.gserviceaccount.com",
		"client_id":      "1234567890",
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	return string(raw), key
}

func TestParseVertexServiceAccount(t *testing.T) {
	raw, _ := testVertexServiceAccountJSON(t)
	sa, err := ParseVertexServiceAccount([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if sa.ProjectID != "demo-project" || sa.ClientEmail != "svc@demo-project.iam.gserviceaccount.com" {
		t.Fatalf("unexpected identity: %+v", sa)
	}
	if sa.AuthKind != VertexAuthKindServiceAccount {
		t.Fatalf("auth kind = %q, want %q", sa.AuthKind, VertexAuthKindServiceAccount)
	}
	if sa.PrivateKeyID != "key-id-1" || sa.ClientID != "1234567890" {
		t.Fatalf("unexpected key metadata: %+v", sa)
	}

	// 缺字段必须明确报错，而不是生成一个无法换票的账号。
	for _, missing := range []string{"project_id", "client_email", "private_key"} {
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		delete(doc, missing)
		broken, _ := json.Marshal(doc)
		if _, err := ParseVertexServiceAccount(broken); err == nil {
			t.Fatalf("missing %s: expected error", missing)
		}
	}
}

func TestParseVertexServiceAccountRejectsNonServiceAccountType(t *testing.T) {
	raw, _ := testVertexServiceAccountJSON(t)
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	doc["type"] = "authorized_user"
	broken, _ := json.Marshal(doc)
	if _, err := ParseVertexServiceAccount(broken); err == nil {
		t.Fatal("expected error for authorized_user type")
	}
}

func TestSignVertexAssertion(t *testing.T) {
	raw, key := testVertexServiceAccountJSON(t)
	sa, err := ParseVertexServiceAccount([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	assertion, err := SignVertexAssertion(sa.ClientEmail, sa.PrivateKey, now)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		t.Fatalf("assertion has %d segments, want 3", len(parts))
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	var header map[string]string
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	if header["alg"] != "RS256" || header["typ"] != "JWT" {
		t.Fatalf("unexpected header: %v", header)
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	var claims struct {
		Iss   string `json:"iss"`
		Scope string `json:"scope"`
		Aud   string `json:"aud"`
		Exp   int64  `json:"exp"`
		Iat   int64  `json:"iat"`
	}
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if claims.Iss != sa.ClientEmail {
		t.Fatalf("iss = %q, want %q", claims.Iss, sa.ClientEmail)
	}
	if claims.Aud != vertexTokenEndpoint {
		t.Fatalf("aud = %q, want %q", claims.Aud, vertexTokenEndpoint)
	}
	if claims.Scope != vertexScope {
		t.Fatalf("scope = %q, want %q", claims.Scope, vertexScope)
	}
	if claims.Iat != now.Unix() || claims.Exp != now.Add(vertexAssertionLifetime).Unix() {
		t.Fatalf("unexpected times: iat=%d exp=%d", claims.Iat, claims.Exp)
	}

	// 签名必须能被对应公钥验证,否则换票一定失败。
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
}

func TestSignVertexAssertionRejectsBrokenKey(t *testing.T) {
	if _, err := SignVertexAssertion("svc@example.com", "not-a-pem", time.Now()); err == nil {
		t.Fatal("expected error for non-PEM private key")
	}
	if _, err := SignVertexAssertion("", "-----BEGIN PRIVATE KEY-----\n", time.Now()); err == nil {
		t.Fatal("expected error for empty client_email")
	}
}

func TestVertexAPIBaseURL(t *testing.T) {
	cases := []struct {
		region string
		want   string
	}{
		{"", "https://aiplatform.googleapis.com/v1/projects/p/locations/global"},
		{"global", "https://aiplatform.googleapis.com/v1/projects/p/locations/global"},
		{"US-Central1", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1"},
		{"us", "https://aiplatform.us.rep.googleapis.com/v1/projects/p/locations/us"},
	}
	for _, tc := range cases {
		if got := VertexAPIBaseURL("", "p", tc.region); got != tc.want {
			t.Fatalf("region %q: got %q, want %q", tc.region, got, tc.want)
		}
	}
	// 自定义 base URL 只追加项目/区域路径,不改主机名。
	if got := VertexAPIBaseURL("https://proxy.local/vertex", "p", "us-central1"); got != "https://proxy.local/vertex/projects/p/locations/us-central1" {
		t.Fatalf("custom base: got %q", got)
	}
}
