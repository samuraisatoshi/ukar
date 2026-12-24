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
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/workspace?tool_style=underscore", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	byName := make(map[string]map[string]json.RawMessage, len(env.Result.Tools))
	for _, tl := range env.Result.Tools {
		byName[tl.Name] = tl.InputSchema.Properties
	}
	for _, want := range []string{"workspace_update", "context_session-finish", "memory_audit"} {
		props, ok := byName[want]
		if !ok {
			t.Fatalf("missing tool %q in /mcp/workspace", want)
		}
		if _, hasWS := props["workspace_id"]; !hasWS {
			t.Errorf("tool %q must expose workspace_id in inputSchema.properties", want)
		}
	}
	for _, free := range []string{"workspace_list", "workspace_info", "workspace_register"} {
		props, ok := byName[free]
		if !ok {
			t.Fatalf("missing free tool %q in /mcp/workspace", free)
		}
		if _, hasWS := props["workspace_id"]; hasWS {
			t.Errorf("workspace-free tool %q must NOT have injected workspace_id", free)
		}
	}

	// Verify handoff_generate on /mcp/code?tool_style=underscore exposes workspace_id.
	codeRec := httptest.NewRecorder()
	codeReq := httptest.NewRequest(http.MethodPost, "/mcp/code?tool_style=underscore", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	codeReq.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(codeRec, codeReq)
	if codeRec.Code != http.StatusOK {
		t.Fatalf("code tools/list HTTP %d: %s", codeRec.Code, codeRec.Body.String())
	}
	var codeEnv struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(codeRec.Body.Bytes(), &codeEnv); err != nil {
		t.Fatalf("decode code tools/list: %v", err)
	}
	foundHandoff := false
	for _, tl := range codeEnv.Result.Tools {
		if tl.Name == "handoff_generate" {
			foundHandoff = true
			if _, hasWS := tl.InputSchema.Properties["workspace_id"]; !hasWS {
				t.Errorf("handoff_generate on /mcp/code must expose workspace_id")
			}
		}
	}
	if !foundHandoff {
		t.Fatalf("missing handoff_generate on /mcp/code")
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
