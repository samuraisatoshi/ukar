package mcpgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestGateway_FailClosedRBACAndStreaming(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	tokens := rbacapp.NewBotTokenService(func() time.Time { return now })

	var forwarded atomic.Int32
	gw := NewGateway(tokens, func(_ context.Context, ws, tool string, args json.RawMessage) (json.RawMessage, error) {
		forwarded.Add(1)
		out, _ := json.Marshal(map[string]any{"ws": ws, "tool": tool, "ok": true, "args": string(args)})
		return out, nil
	})
	mux := http.NewServeMux()
	gw.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	issued, err := tokens.Issue(rbacapp.IssueBotTokenRequest{
		WorkspaceID: "ws-a",
		WorkerID:    "w-remote-1",
		RunID:       "r-1",
		CardID:      "CD-SWARM-12",
		CardTaskID:  "CD-SWARM-12-T01",
		TTL:         5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	call := func(token, ws, task, accept, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp/v1/stream", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if ws != "" {
			req.Header.Set("X-Ukar-Workspace", ws)
		}
		if task != "" {
			req.Header.Set("X-Ukar-CardTask-ID", task)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("HTTP call: %v", err)
		}
		return resp
	}

	listBody := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	// 1. Missing token -> 401
	if resp := call("", "ws-a", "CD-SWARM-12-T01", "", listBody); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status=%d, want 401", resp.StatusCode)
	}
	// 2. Cross-workspace -> 403
	if resp := call(issued.RawToken, "ws-b", "CD-SWARM-12-T01", "", listBody); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-workspace status=%d, want 403", resp.StatusCode)
	}
	// 3. Cross-task -> 403
	if resp := call(issued.RawToken, "ws-a", "CD-SWARM-12-T02", "", listBody); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-task status=%d, want 403", resp.StatusCode)
	}
	// 4. Disallowed tool -> 403
	badTool := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"workspace.delete","arguments":{"workspace_id":"ws-a"}}}`
	if resp := call(issued.RawToken, "ws-a", "CD-SWARM-12-T01", "", badTool); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed tool status=%d, want 403", resp.StatusCode)
	}
	// 5. Valid scoped SSE tools/call -> 200 + Mcp-Session-Id + SSE framing
	goodTool := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"cardtask.update","arguments":{"workspace_id":"ws-a","card_task_id":"CD-SWARM-12-T01"}}}`
	resp := call(issued.RawToken, "ws-a", "CD-SWARM-12-T01", "text/event-stream", goodTool)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid SSE call status=%d, want 200", resp.StatusCode)
	}
	sid := resp.Header.Get("Mcp-Session-Id")
	if sid == "" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected Mcp-Session-Id and SSE Content-Type, got sid=%q ct=%q", sid, resp.Header.Get("Content-Type"))
	}
	if forwarded.Load() != 1 {
		t.Fatalf("forwarded=%d, want 1", forwarded.Load())
	}
	// 6. Expired token -> 401
	expIssued, _ := tokens.Issue(rbacapp.IssueBotTokenRequest{
		WorkspaceID: "ws-a", WorkerID: "w-exp", CardTaskID: "CD-SWARM-12-T01", TTL: time.Minute,
	})
	now = now.Add(2 * time.Minute)
	if resp := call(expIssued.RawToken, "ws-a", "CD-SWARM-12-T01", "", listBody); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token status=%d, want 401", resp.StatusCode)
	}
	// 7. DELETE /mcp/v1/stream atomically revokes token -> subsequent call returns 401
	fresh, _ := tokens.Issue(rbacapp.IssueBotTokenRequest{
		WorkspaceID: "ws-a", WorkerID: "w-del", CardTaskID: "CD-SWARM-12-T01", TTL: 5 * time.Minute,
	})
	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/mcp/v1/stream", nil)
	delReq.Header.Set("Authorization", "Bearer "+fresh.RawToken)
	delReq.Header.Set("X-Ukar-Workspace", "ws-a")
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE stream: resp=%v err=%v", delResp, err)
	}
	if resp := call(fresh.RawToken, "ws-a", "CD-SWARM-12-T01", "", listBody); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token status=%d, want 401", resp.StatusCode)
	}
}

type gwFakeRefs struct{}

func (gwFakeRefs) Put(_ context.Context, _, _, _ string) (string, error) {
	return "ref:art:gw1", nil
}

func TestGateway_CatalogSchemasAndPolicyCapping(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	tokens := rbacapp.NewBotTokenService(nil)
	gw := NewGateway(tokens, func(_ context.Context, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
		items := make([]map[string]any, 40)
		for i := range items {
			items[i] = map[string]any{"id": i, "title": "task"}
		}
		return json.Marshal(map[string]any{"items": items})
	})
	gw.SetCatalog(cat)
	gw.SetPolicy(apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean, Refs: gwFakeRefs{}}))

	mux := http.NewServeMux()
	gw.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	issued, err := tokens.Issue(rbacapp.IssueBotTokenRequest{
		WorkspaceID:  "ws-a",
		WorkerID:     "w-1",
		AllowedTools: []string{"cardtask.list"},
	})
	if err != nil {
		t.Fatal(err)
	}

	post := func(body string) string {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp/v1/stream", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+issued.RawToken)
		req.Header.Set("X-Ukar-Workspace", "ws-a")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%d body=%s", resp.StatusCode, buf.String())
		}
		return buf.String()
	}

	listOut := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if !strings.Contains(listOut, `"inputSchema"`) || !strings.Contains(listOut, `"description"`) {
		t.Fatalf("expected enriched tool schema, got %s", listOut)
	}
	callOut := post(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cardtask.list","arguments":{"workspace_id":"ws-a"}}}`)
	if !strings.Contains(callOut, "ref:art:gw1") {
		t.Fatalf("expected policy-capped output with ref:art:gw1, got %s", callOut)
	}
}
