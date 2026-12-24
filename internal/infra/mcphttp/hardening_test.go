package mcphttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestMCPHardeningRBACAndSessions(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	var lastWS string
	var nextStepCalls int
	pipeline := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastWS = r.Header.Get(httpapi.WorkspaceHeaderName)
		switch r.URL.Path {
		case "/tools/kanban.next-step":
			nextStepCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{"Intent": "review", "work_type": "feature", "Blocked": false})
		case "/tools/kanban.agent-context-resolve":
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": "card", "workspace": lastWS})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean})
	srv := mcphttp.NewServer(cat, pol, pipeline)
	srv.KeepaliveInterval = 50 * time.Millisecond
	mux := http.NewServeMux()
	srv.Register(mux)

	scoped := &rbac.APIKeyClaims{
		KeyID:             "k_scoped",
		AllowedWorkspaces: []string{"ukar"},
		AllowedProfiles:   []string{"core", "kanban"},
	}

	// 1. initialize with unauthorized X-Ukar-Workspace returns 403 and creates no session.
	unauthInit := postRPC(t, mux, "/mcp/core", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		map[string]string{httpapi.WorkspaceHeaderName: "other-ws"}, scoped)
	if unauthInit.Code != http.StatusForbidden {
		t.Fatalf("unauthorized initialize = %d, want 403 body=%s", unauthInit.Code, unauthInit.Body.String())
	}
	if unauthInit.Header().Get("Mcp-Session-Id") != "" {
		t.Fatalf("unauthorized initialize leaked session id: %q", unauthInit.Header().Get("Mcp-Session-Id"))
	}

	// 2. GET without session and unauthorized workspace returns 403.
	getUnauth := httptest.NewRequest(http.MethodGet, "/mcp/core", nil)
	getUnauth.Header.Set(httpapi.WorkspaceHeaderName, "other-ws")
	getUnauth = getUnauth.WithContext(httpapi.WithAPIKeyClaims(getUnauth.Context(), *scoped))
	getUnauthRec := httptest.NewRecorder()
	mux.ServeHTTP(getUnauthRec, getUnauth)
	if getUnauthRec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized GET = %d, want 403 body=%s", getUnauthRec.Code, getUnauthRec.Body.String())
	}

	// Create valid core session for remaining checks.
	initRec := postRPC(t, mux, "/mcp/core", "", `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`,
		map[string]string{httpapi.WorkspaceHeaderName: "ukar"}, scoped)
	if initRec.Code != http.StatusOK {
		t.Fatalf("valid initialize = %d body=%s", initRec.Code, initRec.Body.String())
	}
	sid := initRec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("missing Mcp-Session-Id")
	}

	// 3. prompts/get with unauthorized workspace returns -32003 and skips kanban.next-step.
	pGet := postRPC(t, mux, "/mcp/core", sid,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"ukar-start-card","arguments":{"card_id":"CD-1","workspace_id":"other-ws"}}}`,
		nil, scoped)
	if !strings.Contains(pGet.Body.String(), "-32003") || nextStepCalls != 0 {
		t.Fatalf("prompts/get leak: nextStepCalls=%d body=%s", nextStepCalls, pGet.Body.String())
	}

	// 4. resources/read forwards the validated URI workspace in X-Ukar-Workspace even if header differs.
	multiWS := &rbac.APIKeyClaims{
		KeyID:             "k_multi",
		AllowedWorkspaces: []string{"ukar", "other-ws"},
		AllowedProfiles:   []string{"core"},
	}
	multiInit := postRPC(t, mux, "/mcp/core", "", `{"jsonrpc":"2.0","id":40,"method":"initialize","params":{}}`, nil, multiWS)
	multiSid := multiInit.Header().Get("Mcp-Session-Id")
	resRead := postRPC(t, mux, "/mcp/core", multiSid,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"ukar://ukar/agent-context/card/CD-1"}}`,
		map[string]string{httpapi.WorkspaceHeaderName: "other-ws"}, multiWS)
	if resRead.Code != http.StatusOK || lastWS != "ukar" {
		t.Fatalf("resources/read header mismatch: code=%d lastWS=%q body=%s", resRead.Code, lastWS, resRead.Body.String())
	}

	// 5. POST with unknown session ID returns 404.
	unknownPost := postRPC(t, mux, "/mcp/core", "mcp-does-not-exist", `{"jsonrpc":"2.0","id":5,"method":"ping"}`, nil, scoped)
	if unknownPost.Code != http.StatusNotFound {
		t.Fatalf("POST unknown session = %d, want 404", unknownPost.Code)
	}

	// 6. Cross-profile GET and DELETE return 404 and leave the core session intact.
	crossGet := httptest.NewRequest(http.MethodGet, "/mcp/kanban", nil)
	crossGet.Header.Set("Mcp-Session-Id", sid)
	crossGet = crossGet.WithContext(httpapi.WithAPIKeyClaims(crossGet.Context(), *scoped))
	crossGetRec := httptest.NewRecorder()
	mux.ServeHTTP(crossGetRec, crossGet)
	if crossGetRec.Code != http.StatusNotFound {
		t.Fatalf("cross-profile GET = %d, want 404", crossGetRec.Code)
	}

	crossDel := httptest.NewRequest(http.MethodDelete, "/mcp/kanban", nil)
	crossDel.Header.Set("Mcp-Session-Id", sid)
	crossDel = crossDel.WithContext(httpapi.WithAPIKeyClaims(crossDel.Context(), *scoped))
	crossDelRec := httptest.NewRecorder()
	mux.ServeHTTP(crossDelRec, crossDel)
	if crossDelRec.Code != http.StatusNotFound {
		t.Fatalf("cross-profile DELETE = %d, want 404", crossDelRec.Code)
	}

	// Session still works on core.
	stillAlive := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":6,"method":"ping"}`, nil, scoped)
	if stillAlive.Code != http.StatusOK {
		t.Fatalf("core session should remain alive, got %d", stillAlive.Code)
	}

	// Delete on owning profile succeeds, then POST returns 404.
	ownDel := httptest.NewRequest(http.MethodDelete, "/mcp/core", nil)
	ownDel.Header.Set("Mcp-Session-Id", sid)
	ownDel = ownDel.WithContext(httpapi.WithAPIKeyClaims(ownDel.Context(), *scoped))
	ownDelRec := httptest.NewRecorder()
	mux.ServeHTTP(ownDelRec, ownDel)
	if ownDelRec.Code != http.StatusOK {
		t.Fatalf("owning DELETE = %d, want 200", ownDelRec.Code)
	}
	afterDel := postRPC(t, mux, "/mcp/core", sid, `{"jsonrpc":"2.0","id":7,"method":"ping"}`, nil, scoped)
	if afterDel.Code != http.StatusNotFound {
		t.Fatalf("POST deleted session = %d, want 404", afterDel.Code)
	}

	// Ensure GET on valid session still works cleanly under httptest.Server.
	ts := httptest.NewServer(mux)
	defer ts.Close()
	init2 := postRPC(t, mux, "/mcp/core", "", `{"jsonrpc":"2.0","id":8,"method":"initialize","params":{}}`, nil, nil)
	sid2 := init2.Header().Get("Mcp-Session-Id")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	validGet, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp/core", nil)
	validGet.Header.Set("Mcp-Session-Id", sid2)
	resp, err := http.DefaultClient.Do(validGet)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid GET = %d, want 200", resp.StatusCode)
	}
}

func TestMCPHardeningNestedWorkspaceBypass(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	var pipelineCalls int
	pipeline := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pipelineCalls++
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean})
	srv := mcphttp.NewServer(cat, pol, pipeline)
	mux := http.NewServeMux()
	srv.Register(mux)

	scoped := &rbac.APIKeyClaims{
		KeyID:             "k_scoped",
		AllowedWorkspaces: []string{"ukar"},
		AllowedProfiles:   []string{"core"},
	}

	cases := []struct {
		name string
		body string
	}{
		{
			name: "nested payload workspace_id",
			body: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"cardtask.manage","arguments":{"workspace_id":"ukar","action":"list","payload":{"workspace_id":"other-ws"}}}}`,
		},
		{
			name: "nested args workspace_id",
			body: `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cardtask.manage","arguments":{"workspace_id":"ukar","action":"list","args":{"workspace_id":"other-ws"}}}}`,
		},
		{
			name: "conflicting workspaceId",
			body: `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"cardtask.manage","arguments":{"workspace_id":"ukar","workspaceId":"other-ws","action":"list","payload":{}}}}`,
		},
		{
			name: "case-insensitive nested WORKSPACE_ID",
			body: `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"cardtask.manage","arguments":{"workspace_id":"ukar","action":"list","payload":{"WORKSPACE_ID":"other-ws"}}}}`,
		},
	}
	for _, tc := range cases {
		rec := postRPC(t, mux, "/mcp/core", "", tc.body, nil, scoped)
		if !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), `not authorized for workspace \"other-ws\"`) {
			t.Fatalf("%s: expected workspace denial, got %s", tc.name, rec.Body.String())
		}
		if pipelineCalls != 0 {
			t.Fatalf("%s: expected ToolPipeline not to be called, got %d", tc.name, pipelineCalls)
		}
	}
}

func TestSessionStoreTTLAndMaxSessions(t *testing.T) {
	now := time.Date(2026, 12, 23, 18, 0, 0, 0, time.UTC)
	store := mcphttp.NewSessionStore(func() time.Time { return now })
	store.TTL = 10 * time.Minute
	store.MaxSessions = 2

	s1 := store.Create("core", "ukar", false)
	now = now.Add(1 * time.Minute)
	s2 := store.Create("core", "ukar", false)
	// Touch s1 so s2 becomes least-recently-seen.
	now = now.Add(1 * time.Minute)
	if _, ok := store.Get(s1.ID); !ok {
		t.Fatal("expected s1 to be present")
	}
	now = now.Add(1 * time.Minute)
	s3 := store.Create("core", "ukar", false)

	if _, ok := store.Get(s2.ID); ok {
		t.Fatal("expected LRU session s2 to be evicted at capacity")
	}
	if _, ok := store.Get(s1.ID); !ok {
		t.Fatal("expected refreshed session s1 to remain")
	}
	if _, ok := store.Get(s3.ID); !ok {
		t.Fatal("expected newest session s3 to remain")
	}

	// Advance past TTL: both remaining sessions expire.
	now = now.Add(11 * time.Minute)
	if _, ok := store.Get(s1.ID); ok {
		t.Fatal("expected s1 to expire past TTL")
	}
	if _, ok := store.Get(s3.ID); ok {
		t.Fatal("expected s3 to expire past TTL")
	}
}

func TestMCPSessionKeyBindingIsolation(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv := mcphttp.NewServer(cat, apppolicy.NewService(apppolicy.Options{}), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	mux := http.NewServeMux()
	srv.Register(mux)

	keyA := rbac.APIKeyClaims{KeyID: "key-a", AllowedProfiles: []string{"core"}, AllowedWorkspaces: []string{"ukar"}}
	keyB := rbac.APIKeyClaims{KeyID: "key-b", AllowedProfiles: []string{"core"}, AllowedWorkspaces: []string{"ukar"}}
	admin := rbac.APIKeyClaims{IsAdmin: true}

	doReq := func(method, path, body, sid string, claims *rbac.APIKeyClaims) *httptest.ResponseRecorder {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if claims != nil {
			ctx = httpapi.WithAPIKeyClaims(ctx, *claims)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(httpapi.WorkspaceHeaderName, "ukar")
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Key A creates a session.
	initRec := doReq(http.MethodPost, "/mcp/core", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, "", &keyA)
	if initRec.Code != http.StatusOK {
		t.Fatalf("keyA init = %d body=%s", initRec.Code, initRec.Body.String())
	}
	sid := initRec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("missing Mcp-Session-Id")
	}

	// Key B cannot POST, GET SSE, or DELETE Key A's session.
	for _, tc := range []struct{ method, body string }{
		{http.MethodPost, `{"jsonrpc":"2.0","id":2,"method":"ping"}`},
		{http.MethodGet, ""},
		{http.MethodDelete, ""},
	} {
		rec := doReq(tc.method, "/mcp/core", tc.body, sid, &keyB)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("cross-key %s = %d, want 404 body=%s", tc.method, rec.Code, rec.Body.String())
		}
	}

	// Unauthenticated loopback cannot hijack Key A's session.
	if rec := doReq(http.MethodPost, "/mcp/core", `{"jsonrpc":"2.0","id":3,"method":"ping"}`, sid, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("loopback hijack POST = %d, want 404", rec.Code)
	}
	if rec := doReq(http.MethodDelete, "/mcp/core", "", sid, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("loopback hijack DELETE = %d, want 404", rec.Code)
	}

	// Key A's session is still alive and works for Key A and admin.
	if rec := doReq(http.MethodPost, "/mcp/core", `{"jsonrpc":"2.0","id":4,"method":"ping"}`, sid, &keyA); rec.Code != http.StatusOK {
		t.Fatalf("same-key POST = %d, want 200", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/mcp/core", `{"jsonrpc":"2.0","id":5,"method":"ping"}`, sid, &admin); rec.Code != http.StatusOK {
		t.Fatalf("admin POST = %d, want 200", rec.Code)
	}
	// Key A closes its own session cleanly.
	if rec := doReq(http.MethodDelete, "/mcp/core", "", sid, &keyA); rec.Code != http.StatusOK {
		t.Fatalf("same-key DELETE = %d, want 200", rec.Code)
	}
}

func TestMCPToolStyleUnderscore(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	var gotPath string
	srv := mcphttp.NewServer(cat, apppolicy.NewService(apppolicy.Options{}), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{"Intent": "review", "Blocked": false})
	}))
	mux := http.NewServeMux()
	srv.Register(mux)

	post := func(target, sid, body string, hdrs map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(httpapi.WorkspaceHeaderName, "ukar")
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Initialize with ?tool_style=underscore.
	initRec := post("/mcp/kanban?tool_style=underscore", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, nil)
	if initRec.Code != http.StatusOK {
		t.Fatalf("init = %d body=%s", initRec.Code, initRec.Body.String())
	}
	sid := initRec.Header().Get("Mcp-Session-Id")

	// tools/list inherits session tool_style and emits zero dotted names.
	listRec := post("/mcp/kanban", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list = %d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	var foundNextStep bool
	for _, td := range listResp.Result.Tools {
		if strings.Contains(td.Name, ".") {
			t.Fatalf("unexpected dotted tool name in underscore mode: %q", td.Name)
		}
		if td.Name == "kanban_next-step" {
			foundNextStep = true
		}
	}
	if !foundNextStep {
		t.Fatalf("expected kanban_next-step in underscore tools/list")
	}

	// tools/call with underscore alias inherits session style and dispatches to canonical dotted endpoint.
	callRec := post("/mcp/kanban", sid, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"kanban_next-step","arguments":{"workspace_id":"ukar"}}}`, nil)
	if callRec.Code != http.StatusOK || strings.Contains(callRec.Body.String(), `"isError":true`) || gotPath != "/tools/kanban.next-step" {
		t.Fatalf("underscore call code=%d gotPath=%q body=%s", callRec.Code, gotPath, callRec.Body.String())
	}

	// Explicit X-Ukar-Tool-Style header works without a session.
	hdrList := post("/mcp/kanban", "", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, map[string]string{mcphttp.ToolStyleHeaderName: "underscore"})
	if hdrList.Code != http.StatusOK || !strings.Contains(hdrList.Body.String(), `"kanban_next-step"`) {
		t.Fatalf("header underscore list failed: %d %s", hdrList.Code, hdrList.Body.String())
	}

	// Default dot mode remains unchanged.
	dotList := post("/mcp/kanban", "", `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`, nil)
	if dotList.Code != http.StatusOK || !strings.Contains(dotList.Body.String(), `"kanban.next-step"`) {
		t.Fatalf("default dot mode regressed: %d", dotList.Code)
	}

	// Invalid tool_style returns HTTP 400.
	badRec := post("/mcp/kanban?tool_style=bogus", "", `{"jsonrpc":"2.0","id":6,"method":"tools/list"}`, nil)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid tool_style = %d, want 400 body=%s", badRec.Code, badRec.Body.String())
	}
}
