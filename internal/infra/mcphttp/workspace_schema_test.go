package mcphttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

type capturedCall struct {
	Method    string
	Path      string
	Workspace string
	Body      string
}

func newWorkspaceSchemaMux(t *testing.T) (*http.ServeMux, *[]capturedCall) {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean, Refs: &memRefs{}})
	var calls []capturedCall
	pipeline := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, capturedCall{
			Method:    r.Method,
			Path:      r.URL.Path,
			Workspace: r.Header.Get(httpapi.WorkspaceHeaderName),
			Body:      string(raw),
		})
		if r.URL.Path == "/tools/memory.audit" {
			var strict struct {
				Verify bool `json:"verify"`
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&strict); err != nil {
				http.Error(w, `{"error":"strict decode failed: `+err.Error()+`"}`, http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := mcphttp.NewServer(cat, pol, pipeline)
	mux := http.NewServeMux()
	srv.Register(mux)
	return mux, &calls
}

func TestWorkspaceSchemaInjection_UnderscoreToolsList(t *testing.T) {
	mux, _ := newWorkspaceSchemaMux(t)
	type toolListEnv struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]json.RawMessage `json:"properties"`
					Required   []string                   `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	listTools := func(path string, headers map[string]string, claims *rbac.APIKeyClaims) map[string]struct {
		props    map[string]json.RawMessage
		required []string
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if claims != nil {
			req = req.WithContext(httpapi.WithAPIKeyClaims(context.Background(), *claims))
		}
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("tools/list %s HTTP %d: %s", path, rec.Code, rec.Body.String())
		}
		var env toolListEnv
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode tools/list: %v", err)
		}
		out := make(map[string]struct {
			props    map[string]json.RawMessage
			required []string
		}, len(env.Result.Tools))
		for _, tl := range env.Result.Tools {
			out[tl.Name] = struct {
				props    map[string]json.RawMessage
				required []string
			}{props: tl.InputSchema.Properties, required: tl.InputSchema.Required}
		}
		return out
	}
	hasReq := func(list []string, key string) bool {
		for _, v := range list {
			if v == key {
				return true
			}
		}
		return false
	}

	// Unpinned /mcp/workspace?tool_style=underscore requires workspace_id on non-implicit scoped tools.
	byName := listTools("/mcp/workspace?tool_style=underscore", nil, nil)
	for _, want := range []string{"workspace_update", "context_session-finish", "memory_audit"} {
		info, ok := byName[want]
		if !ok {
			t.Fatalf("missing tool %q in /mcp/workspace", want)
		}
		if _, hasWS := info.props["workspace_id"]; !hasWS {
			t.Errorf("tool %q must expose workspace_id in inputSchema.properties", want)
		}
	}
	for _, reqTool := range []string{"context_session-finish", "memory_audit"} {
		if !hasReq(byName[reqTool].required, "workspace_id") {
			t.Errorf("unpinned tool %q must require workspace_id, got required=%v", reqTool, byName[reqTool].required)
		}
	}
	if hasReq(byName["workspace_update"].required, "workspace_id") {
		t.Errorf("implicit-id tool workspace_update must not force workspace_id in required, got %v", byName["workspace_update"].required)
	}
	for _, free := range []string{"workspace_list", "workspace_info", "workspace_register"} {
		info, ok := byName[free]
		if !ok {
			t.Fatalf("missing free tool %q in /mcp/workspace", free)
		}
		if _, hasWS := info.props["workspace_id"]; hasWS {
			t.Errorf("workspace-free tool %q must NOT have injected workspace_id", free)
		}
	}

	// Pinned via header, query, or single-workspace scoped API key keeps workspace_id optional.
	pinnedHeader := listTools("/mcp/workspace?tool_style=underscore", map[string]string{httpapi.WorkspaceHeaderName: "ukar"}, nil)
	if hasReq(pinnedHeader["memory_audit"].required, "workspace_id") {
		t.Errorf("header-pinned memory_audit should keep workspace_id optional, got %v", pinnedHeader["memory_audit"].required)
	}
	pinnedQuery := listTools("/mcp/workspace?tool_style=underscore&workspace_id=ukar", nil, nil)
	if hasReq(pinnedQuery["memory_audit"].required, "workspace_id") {
		t.Errorf("query-pinned memory_audit should keep workspace_id optional, got %v", pinnedQuery["memory_audit"].required)
	}
	singleKey := &rbac.APIKeyClaims{KeyID: "k-single", AllowedProfiles: []string{"workspace"}, AllowedWorkspaces: []string{"ukar"}}
	pinnedKey := listTools("/mcp/workspace?tool_style=underscore", nil, singleKey)
	if hasReq(pinnedKey["memory_audit"].required, "workspace_id") {
		t.Errorf("single-workspace API key memory_audit should keep workspace_id optional, got %v", pinnedKey["memory_audit"].required)
	}

	// Verify handoff_generate on /mcp/code?tool_style=underscore exposes and requires workspace_id when unpinned.
	codeTools := listTools("/mcp/code?tool_style=underscore", nil, nil)
	handoff, ok := codeTools["handoff_generate"]
	if !ok {
		t.Fatalf("missing handoff_generate on /mcp/code")
	}
	if _, hasWS := handoff.props["workspace_id"]; !hasWS {
		t.Errorf("handoff_generate on /mcp/code must expose workspace_id")
	}
	if !hasReq(handoff.required, "workspace_id") {
		t.Errorf("unpinned handoff_generate on /mcp/code must require workspace_id, got %v", handoff.required)
	}
	refRead, ok := codeTools["ref_read"]
	if !ok {
		t.Fatalf("missing ref_read on /mcp/code")
	}
	if _, hasWS := refRead.props["workspace_id"]; !hasWS {
		t.Errorf("ref_read on /mcp/code must expose optional workspace_id")
	}
	if hasReq(refRead.required, "workspace_id") {
		t.Errorf("ref_read on /mcp/code must keep workspace_id optional, got %v", refRead.required)
	}
}

func TestAdminOnlyGlobalToolsRBAC(t *testing.T) {
	mux, _ := newWorkspaceSchemaMux(t)
	call := func(profile, rpc string, claims rbac.APIKeyClaims) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/mcp/"+profile+"?tool_style=underscore", strings.NewReader(rpc))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(httpapi.WithAPIKeyClaims(context.Background(), claims))
		mux.ServeHTTP(rec, req)
		return rec.Body.String()
	}

	nonAdmin := rbac.APIKeyClaims{
		KeyID:             "key-scoped",
		IsAdmin:           false,
		AllowedProfiles:   []string{"data", "code"},
		AllowedWorkspaces: []string{"WS-A"},
	}
	admin := rbac.APIKeyClaims{
		KeyID:   "key-admin",
		IsAdmin: true,
	}

	for _, tc := range []struct {
		profile string
		rpc     string
		tool    string
	}{
		{"data", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"oracle_guide-factory-run","arguments":{"tool_name":"kanban.card-get"}}}`, "oracle.guide-factory-run"},
		{"data", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"oracle_guide-factory-batch","arguments":{"tool_names":["kanban.card-get"]}}}`, "oracle.guide-factory-batch"},
		{"data", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"oracle_guide-factory-approve","arguments":{"id":"gf-1"}}}`, "oracle.guide-factory-approve"},
		{"data", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"oracle_guide-factory-reject","arguments":{"id":"gf-1","reason":"nope"}}}`, "oracle.guide-factory-reject"},
		{"code", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"config_set","arguments":{"key":"k","value":"v"}}}`, "config.set"},
		{"code", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"config_reset","arguments":{"key":"k"}}}`, "config.reset"},
	} {
		out := call(tc.profile, tc.rpc, nonAdmin)
		if !strings.Contains(out, "rbac: "+tc.tool+" requires an admin API key") {
			t.Fatalf("%s non-admin: expected admin RBAC error, got %s", tc.tool, out)
		}
		adminOut := call(tc.profile, tc.rpc, admin)
		if strings.Contains(adminOut, "requires an admin API key") {
			t.Fatalf("%s admin: unexpectedly blocked by admin RBAC check: %s", tc.tool, adminOut)
		}
	}
}

func TestWorkspaceConflictAndFailClosed(t *testing.T) {
	mux, calls := newWorkspaceSchemaMux(t)
	post := func(path, body string, headers map[string]string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Initialize session pinned to WS-A.
	initRec := post("/mcp/workspace?tool_style=underscore&workspace_id=WS-A", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, nil)
	sid := initRec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatalf("expected Mcp-Session-Id from initialize, got %s", initRec.Body.String())
	}

	cases := []struct {
		name    string
		rpc     string
		headers map[string]string
		wantSub string
	}{
		{
			name:    "unpinned missing workspace_id fails closed",
			rpc:     `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_audit","arguments":{"verify":false}}}`,
			wantSub: "workspace not resolved",
		},
		{
			name:    "header WS-A conflicts with arg WS-B",
			rpc:     `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory_audit","arguments":{"workspace_id":"WS-B","verify":false}}}`,
			headers: map[string]string{httpapi.WorkspaceHeaderName: "WS-A"},
			wantSub: "workspace conflict",
		},
		{
			name:    "session WS-A conflicts with arg WS-B",
			rpc:     `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"memory_audit","arguments":{"workspace_id":"WS-B","verify":false}}}`,
			headers: map[string]string{"Mcp-Session-Id": sid},
			wantSub: "workspace conflict",
		},
		{
			name:    "arg workspace_id WS-A conflicts with workspaceId WS-B",
			rpc:     `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory_audit","arguments":{"workspace_id":"WS-A","workspaceId":"WS-B","verify":false}}}`,
			wantSub: "workspace conflict",
		},
		{
			name:    "workspace_update workspace_id WS-A conflicts with id WS-B",
			rpc:     `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"workspace_update","arguments":{"workspace_id":"WS-A","id":"WS-B","description":"x"}}}`,
			wantSub: "workspace conflict",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(*calls)
			rec := post("/mcp/workspace?tool_style=underscore", tc.rpc, tc.headers)
			body := rec.Body.String()
			if !strings.Contains(body, `"isError":true`) || !strings.Contains(body, tc.wantSub) {
				t.Fatalf("expected isError containing %q, got %s", tc.wantSub, body)
			}
			if len(*calls) != before {
				t.Fatalf("expected 0 dispatches on failure, got %d", len(*calls)-before)
			}
		})
	}

	// M1: multi-value headers, multi-value/case-variant query params, and conflicting initialize pin.
	m1Cases := []struct {
		name    string
		path    string
		headers []string
		rpc     string
		want400 bool
	}{
		{
			name:    "duplicate X-Ukar-Workspace headers conflict",
			path:    "/mcp/workspace?tool_style=underscore",
			headers: []string{"WS-A", "WS-B"},
			rpc:     `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"memory_audit","arguments":{"verify":false}}}`,
		},
		{
			name: "duplicate query workspace_id conflict",
			path: "/mcp/workspace?tool_style=underscore&workspace_id=WS-A&workspace_id=WS-B",
			rpc:  `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"memory_audit","arguments":{"verify":false}}}`,
		},
		{
			name: "mixed camelCase query workspace_id and workspaceId conflict",
			path: "/mcp/workspace?tool_style=underscore&workspace_id=WS-A&workspaceId=WS-B",
			rpc:  `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"memory_audit","arguments":{"verify":false}}}`,
		},
		{
			name:    "header WS-A conflicts with upper-case WORKSPACE_ID query",
			path:    "/mcp/workspace?tool_style=underscore&WORKSPACE_ID=WS-B",
			headers: []string{"WS-A"},
			rpc:     `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"memory_audit","arguments":{"verify":false}}}`,
		},
		{
			name:    "initialize rejects conflicting header and query workspace",
			path:    "/mcp/workspace?tool_style=underscore&workspace_id=WS-B",
			headers: []string{"WS-A"},
			rpc:     `{"jsonrpc":"2.0","id":11,"method":"initialize","params":{}}`,
			want400: true,
		},
	}
	for _, tc := range m1Cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(*calls)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.rpc))
			req.Header.Set("Content-Type", "application/json")
			for _, h := range tc.headers {
				req.Header.Add(httpapi.WorkspaceHeaderName, h)
			}
			mux.ServeHTTP(rec, req)
			if tc.want400 {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "workspace conflict") {
					t.Fatalf("expected HTTP 400 workspace conflict, got %d %s", rec.Code, rec.Body.String())
				}
			} else if !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), "workspace conflict") {
				t.Fatalf("expected isError workspace conflict, got %s", rec.Body.String())
			}
			if len(*calls) != before {
				t.Fatalf("expected 0 dispatches on conflict, got %d", len(*calls)-before)
			}
		})
	}
}

func TestWorkspaceSchemaInjection_StripAndImplicitRBAC(t *testing.T) {
	mux, calls := newWorkspaceSchemaMux(t)
	call := func(body string, claims *rbac.APIKeyClaims) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/mcp/workspace?tool_style=underscore", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if claims != nil {
			req = req.WithContext(httpapi.WithAPIKeyClaims(context.Background(), *claims))
		}
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	// Strict DisallowUnknownFields handler succeeds with injected workspace_id stripped.
	out := call(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_audit","arguments":{"workspace_id":"WS-A","verify":false}}}`, nil)
	if strings.Contains(out, `"isError":true`) {
		t.Fatalf("memory_audit failed: %s", out)
	}
	last := (*calls)[len(*calls)-1]
	if last.Workspace != "WS-A" || strings.Contains(last.Body, "workspace_id") {
		t.Fatalf("expected X-Ukar-Workspace=WS-A and stripped body, got ws=%q body=%s", last.Workspace, last.Body)
	}

	// workspace_update succeeds with only {"id":"WS-A"} and no workspace_id/header.
	out = call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"workspace_update","arguments":{"id":"WS-A","description":"d"}}}`, nil)
	if strings.Contains(out, `"isError":true`) {
		t.Fatalf("workspace_update failed: %s", out)
	}
	last = (*calls)[len(*calls)-1]
	if last.Workspace != "WS-A" {
		t.Fatalf("expected implicit workspace WS-A, got %q", last.Workspace)
	}

	// Scoped API key restricted to WS-A must be blocked from updating WS-B or renaming into WS-B.
	scoped := &rbac.APIKeyClaims{
		KeyID:             "key-a",
		AllowedWorkspaces: []string{"WS-A"},
		AllowedProfiles:   []string{"workspace"},
	}
	out = call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"workspace_update","arguments":{"id":"WS-B"}}}`, scoped)
	if !strings.Contains(out, "rbac:") {
		t.Fatalf("expected RBAC denial for workspace_update WS-B, got %s", out)
	}
	out = call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"workspace_rename","arguments":{"oldId":"WS-A","newId":"WS-B"}}}`, scoped)
	if !strings.Contains(out, "rbac:") {
		t.Fatalf("expected RBAC denial for workspace_rename newId WS-B, got %s", out)
	}

	// Authorized workspace_id or case-variant/duplicate folded keys must NOT bypass RBAC.
	bypassCases := []struct {
		name string
		rpc  string
		hdr  string
	}{
		{"workspace_id A with id B", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"workspace_update","arguments":{"workspace_id":"WS-A","id":"WS-B"}}}`, ""},
		{"header A with id B", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"workspace_update","arguments":{"id":"WS-B"}}}`, "WS-A"},
		{"workspace_id A with folded ID B", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"workspace_update","arguments":{"workspace_id":"WS-A","ID":"WS-B"}}}`, ""},
		{"duplicate folded id A and ID B", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"workspace_update","arguments":{"id":"WS-A","ID":"WS-B"}}}`, ""},
		{"rename oldId A with folded newid B", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"workspace_rename","arguments":{"workspace_id":"WS-A","oldId":"WS-A","newid":"WS-B"}}}`, ""},
		{"rename folded oldid B with newId A", `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"workspace_rename","arguments":{"workspace_id":"WS-A","oldid":"WS-B","newId":"WS-A"}}}`, ""},
	}
	for _, tc := range bypassCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/mcp/workspace?tool_style=underscore", strings.NewReader(tc.rpc))
			req.Header.Set("Content-Type", "application/json")
			if tc.hdr != "" {
				req.Header.Set(httpapi.WorkspaceHeaderName, tc.hdr)
			}
			req = req.WithContext(httpapi.WithAPIKeyClaims(context.Background(), *scoped))
			mux.ServeHTTP(rec, req)
			if !strings.Contains(rec.Body.String(), "rbac:") {
				t.Fatalf("%s: expected RBAC denial, got %s", tc.name, rec.Body.String())
			}
		})
	}
}
