package mcphttp_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

type memRefs struct {
	mu   sync.Mutex
	puts []string
}

func (m *memRefs) Put(_ context.Context, _, _, text string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.puts = append(m.puts, text)
	return "ref:art:cap1", nil
}

func newTestServer(t *testing.T) (*http.ServeMux, *memRefs, *string) {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	refs := &memRefs{}
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean, Refs: refs})
	var lastWS string
	pipeline := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastWS = r.Header.Get(httpapi.WorkspaceHeaderName)
		switch r.URL.Path {
		case "/tools/healthcheck":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/tools/kanban.card-list":
			items := make([]map[string]any, 40)
			for i := range items {
				items[i] = map[string]any{"id": i, "title": "card"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "/tools/kanban.agent-context-resolve":
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": "card", "workspace": lastWS})
		case "/tools/kanban.next-step":
			_ = json.NewEncoder(w).Encode(map[string]any{"Intent": "review", "work_type": "feature", "Blocked": false})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
	srv := mcphttp.NewServer(cat, pol, pipeline)
	srv.KeepaliveInterval = 50 * time.Millisecond
	mux := http.NewServeMux()
	srv.Register(mux)
	return mux, refs, &lastWS
}

func postRPC(t *testing.T, mux http.Handler, path, sessionID, body string, headers map[string]string, claims *rbac.APIKeyClaims) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if claims != nil {
		req = req.WithContext(httpapi.WithAPIKeyClaims(req.Context(), *claims))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestStreamableHTTPMCPFullFlow(t *testing.T) {
	mux, refs, lastWS := newTestServer(t)

	// Unknown profile -> 404.
	if rec := postRPC(t, mux, "/mcp/nope", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown profile = %d, want 404", rec.Code)
	}

	// Scoped API key profile denial -> 403.
	scoped := &rbac.APIKeyClaims{KeyID: "k1", AllowedProfiles: []string{"core"}, AllowedWorkspaces: []string{"ukar"}}
	if rec := postRPC(t, mux, "/mcp/code", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil, scoped); rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden profile = %d, want 403", rec.Code)
	}

	// Initialize creates session.
	initRec := postRPC(t, mux, "/mcp/core?workspace_id=ukar", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, nil, scoped)
	if initRec.Code != http.StatusOK {
		t.Fatalf("initialize = %d body=%s", initRec.Code, initRec.Body.String())
	}
	sid := initRec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("expected Mcp-Session-Id header")
	}

	// Notification returns 202.
	notif := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil, scoped)
	if notif.Code != http.StatusAccepted {
		t.Fatalf("notification = %d, want 202", notif.Code)
	}

	// tools/list returns 27 tools on core.
	listRec := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil, scoped)
	var listResp struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Result.Tools) != 27 {
		t.Fatalf("core tools = %d, want 27", len(listResp.Result.Tools))
	}

	// Workspace scope enforcement on tools/call.
	deniedWS := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"kanban.manage","arguments":{"workspace_id":"other","action":"card-list","payload":{}}}}`, nil, scoped)
	if !strings.Contains(deniedWS.Body.String(), `"isError":true`) {
		t.Fatalf("expected workspace scope error, got %s", deniedWS.Body.String())
	}

	// Workspace resolution precedence: header -> query -> session.
	callRec := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"healthcheck","arguments":{}}}`, nil, scoped)
	if !strings.Contains(callRec.Body.String(), `"status\":\"ok\"`) || *lastWS != "ukar" {
		t.Fatalf("healthcheck failed: ws=%q body=%s", *lastWS, callRec.Body.String())
	}

	// ToolPolicy caps oversized list output behind ref:art:cap1.
	capRec := postRPC(t, mux, "/mcp/kanban", "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"kanban.card-list","arguments":{"workspace_id":"ukar"}}}`, nil, nil)
	if !strings.Contains(capRec.Body.String(), "ref:art:cap1") || len(refs.puts) != 1 {
		t.Fatalf("expected capped ref output: puts=%d body=%s", len(refs.puts), capRec.Body.String())
	}

	// Resources list/read and dynamic agent-context template.
	resRead := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"ukar://agents"}}`, nil, scoped)
	if !strings.Contains(resRead.Body.String(), "ASD-STE100") {
		t.Fatalf("expected ukar://agents text, got %s", resRead.Body.String())
	}
	ctxRead := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"ukar://ukar/agent-context/card/CD-1"}}`, nil, scoped)
	if !strings.Contains(ctxRead.Body.String(), "ukar") {
		t.Fatalf("expected agent-context payload, got %s", ctxRead.Body.String())
	}

	// Prompts list/get with live next-step summary.
	pList := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":8,"method":"prompts/list"}`, nil, scoped)
	if !strings.Contains(pList.Body.String(), "ukar-start-card") {
		t.Fatalf("expected 7 prompts, got %s", pList.Body.String())
	}
	pGet := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":9,"method":"prompts/get","params":{"name":"ukar-start-card","arguments":{"card_id":"CD-1","workspace_id":"ukar"}}}`, nil, scoped)
	if !strings.Contains(pGet.Body.String(), "Live next-step: intent=review") {
		t.Fatalf("expected live next-step summary, got %s", pGet.Body.String())
	}

	// GET SSE stream emits ready event for the owning API key.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(httpapi.WithAPIKeyClaims(r.Context(), *scoped)))
	}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	getReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp/core", nil)
	getReq.Header.Set("Mcp-Session-Id", sid)
	resp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, _ := bufio.NewReader(resp.Body).ReadString('\n')
	if !strings.Contains(line, "event: ready") {
		t.Fatalf("expected SSE ready event, got %q", line)
	}

	// DELETE closes session for the owning API key.
	delReq := httptest.NewRequest(http.MethodDelete, "/mcp/core", bytes.NewReader(nil))
	delReq = delReq.WithContext(httpapi.WithAPIKeyClaims(delReq.Context(), *scoped))
	delReq.Header.Set("Mcp-Session-Id", sid)
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"closed"`) {
		t.Fatalf("DELETE = %d body=%s", delRec.Code, delRec.Body.String())
	}
}
