package admin

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codex2api/auth"
	"github.com/codex2api/database"
)

// 一个结构合法、但 Google 侧已删除的服务账号:私钥能解析,换票必失败。
// 回归点:这种号以前会直接以 active 状态入库,界面上显示「可用」却永远请求失败。
func TestCreateVertexAccountRejectsUnverifiableServiceAccount(t *testing.T) {
	db, err := database.New("sqlite", filepath.Join(t.TempDir(), "vertex.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	probes := 0
	h := &Handler{db: db, probeVertexServiceAccount: func(context.Context, auth.VertexServiceAccount, string) error {
		probes++
		return errors.New("该服务账号无法从 Google 换取访问令牌，可能已被删除或私钥已作废: Google 换票失败: Invalid grant: account not found")
	}}

	_, status, createErr := h.createVertexAccount(context.Background(), vertexAccountPayload{
		ServiceAccountJSON: []byte(`{"type":"service_account","project_id":"gen-lang-client-0981955139","client_email":"dead@759272005769.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nfake\n-----END PRIVATE KEY-----\n"}`),
	})
	if createErr == nil {
		t.Fatal("换票失败的账号不应创建成功")
	}
	if status != 400 {
		t.Fatalf("status = %d, want 400", status)
	}
	if !strings.Contains(createErr.Error(), "无法从 Google 换取访问令牌") {
		t.Fatalf("unexpected error: %v", createErr)
	}
	if probes != 1 {
		t.Fatalf("probes = %d, want 1", probes)
	}

	rows, listErr := db.ListActiveByChannel(context.Background(), database.UpstreamChannelVertex)
	if listErr != nil {
		t.Fatalf("list: %v", listErr)
	}
	if len(rows) != 0 {
		t.Fatalf("未通过验证的账号不应入库, got %d rows", len(rows))
	}
}

// 换票成功才允许入库,并保留 SA 身份字段。
func TestCreateVertexAccountAcceptsVerifiedServiceAccount(t *testing.T) {
	db, err := database.New("sqlite", filepath.Join(t.TempDir(), "vertex.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	h := &Handler{db: db, probeVertexServiceAccount: func(context.Context, auth.VertexServiceAccount, string) error {
		return nil
	}}
	res, status, createErr := h.createVertexAccount(context.Background(), vertexAccountPayload{
		ServiceAccountJSON: []byte(`{"type":"service_account","project_id":"proj-1","client_email":"sa@proj-1.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nfake\n-----END PRIVATE KEY-----\n"}`),
	})
	if createErr != nil {
		t.Fatalf("create: %v", createErr)
	}
	if status != 200 {
		t.Fatalf("status = %d, want 200", status)
	}
	if res == nil || res.ProjectID != "proj-1" {
		t.Fatalf("unexpected result: %+v", res)
	}

	row, rowErr := db.GetAccountByID(context.Background(), res.ID)
	if rowErr != nil || row == nil {
		t.Fatalf("load row: %v", rowErr)
	}
	if got := row.GetCredential(auth.VertexProjectIDCredentialKey); got != "proj-1" {
		t.Fatalf("project_id = %q", got)
	}
	if got := row.GetCredential(auth.VertexClientEmailCredentialKey); got != "sa@proj-1.iam.gserviceaccount.com" {
		t.Fatalf("client_email = %q", got)
	}
	if got := row.GetCredential(auth.VertexAuthKindCredentialKey); !strings.EqualFold(got, auth.VertexAuthKindServiceAccount) {
		t.Fatalf("auth_kind = %q", got)
	}
}
