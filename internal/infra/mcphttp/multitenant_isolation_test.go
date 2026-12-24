package mcphttp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/artifactfs"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
	vaulthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

type e2eWSRoots map[string]string

func (m e2eWSRoots) RootForWorkspace(_ context.Context, wsID string) (string, bool) {
	dir, ok := m[wsID]
	return dir, ok
}

type e2eMemPTY struct {
	sessions map[string]domainpty.PTYSession
}

func (m *e2eMemPTY) Start(_ context.Context, wsID, cmd, ctxStr, exp string, ttl time.Duration) (string, error) {
	id := "pty-" + wsID + "-e2e"
	m.sessions[id] = domainpty.PTYSession{
		ID:             id,
		WorkspaceID:    wsID,
		Command:        cmd,
		Status:         domainpty.SessionStatusRunning,
		Context:        ctxStr,
		ExpectedResult: exp,
		TTL:            ttl,
	}
	return id, nil
}

func (m *e2eMemPTY) Write(_ context.Context, sid, _ string) error {
	if _, ok := m.sessions[sid]; !ok {
		return domainpty.ErrSessionNotFound
	}
	return nil
}

func (m *e2eMemPTY) Read(_ context.Context, sid string) (string, error) {
	if _, ok := m.sessions[sid]; !ok {
		return "", domainpty.ErrSessionNotFound
	}
	return "pty-secret-output-" + sid, nil
}

func (m *e2eMemPTY) Get(_ context.Context, sid string) (*domainpty.PTYSession, error) {
	s, ok := m.sessions[sid]
	if !ok {
		return nil, domainpty.ErrSessionNotFound
	}
	cp := s
	return &cp, nil
}

func (m *e2eMemPTY) Close(_ context.Context, sid string) error {
	if _, ok := m.sessions[sid]; !ok {
		return domainpty.ErrSessionNotFound
	}
	delete(m.sessions, sid)
	return nil
}

func (m *e2eMemPTY) List(_ context.Context, wsID string) ([]domainpty.PTYSession, error) {
	var out []domainpty.PTYSession
	for _, s := range m.sessions {
		if wsID == "" || strings.EqualFold(s.WorkspaceID, wsID) {
			out = append(out, s)
		}
	}
	return out, nil
}

type e2eStack struct {
	mux     *http.ServeMux
	bound   http.Handler
	baseDir string
	dirA    string
	dirB    string
}

type e2eRefPutter struct{ store *artifact.Store }

func (p e2eRefPutter) Put(ctx context.Context, ws, kind, text string) (string, error) {
	return p.store.Put(ctx, ref.Scope{WorkspaceID: ws, WorkspaceOnly: true}, kind, text)
}

func newMultiTenantE2EStack(t *testing.T) *e2eStack {
	t.Helper()
	baseDir := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	t.Setenv("FILE_BASE_PATH", baseDir)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	blobs, err := artifactfs.New(t.TempDir(), logger)
	if err != nil {
		t.Fatalf("artifactfs.New: %v", err)
	}
	store, err := artifact.NewStore(blobs, artifact.Options{Logger: logger})
	if err != nil {
		t.Fatalf("artifact.NewStore: %v", err)
	}
	reg := ref.NewRegistry()
	reg.Register(store)

	inner := http.NewServeMux()
	roots := e2eWSRoots{"client-a": dirA, "client-b": dirB}
	vaulthttp.NewFileManagerWriteHandlers(roots).Register(inner)
	syshttp.NewPtySessionHandlers(&e2eMemPTY{sessions: map[string]domainpty.PTYSession{}}, nil).Register(inner)
	httpapi.NewRefPutHandlers(store, "", nil).Register(inner)
	httpapi.NewRefReadHandlers(reg, "", nil).Register(inner)
	for _, route := range []string{"/tools/config.set", "/tools/oracle.guide-factory-run", "/tools/workspace.update"} {
		inner.HandleFunc("POST "+route, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		})
	}

	resolve := func(_ context.Context, raw string) (string, bool) {
		_, ok := roots[raw]
		return raw, ok
	}
	bound := httpapi.BindRequestWorkspace(resolve)(inner)

	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean, Refs: e2eRefPutter{store: store}})
	srv := mcphttp.NewServer(cat, pol, bound)
	outer := http.NewServeMux()
	srv.Register(outer)
	return &e2eStack{mux: outer, bound: bound, baseDir: baseDir, dirA: dirA, dirB: dirB}
}

func assertNoFile(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); err == nil {
		t.Fatalf("unexpected file exists at %s", p)
	}
}

func TestMultiTenantAdversarialIsolation(t *testing.T) {
	st := newMultiTenantE2EStack(t)

	// 1. Unpinned tools/list enforces required workspace_id on scoped tools and optional on ref_read.
	listRec := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil, nil)
	var listEnv struct {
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
	if err := json.Unmarshal(listRec.Body.Bytes(), &listEnv); err != nil {
		t.Fatal(err)
	}
	toolMeta := map[string]struct {
		props map[string]json.RawMessage
		req   map[string]bool
	}{}
	for _, tl := range listEnv.Result.Tools {
		rm := map[string]bool{}
		for _, k := range tl.InputSchema.Required {
			rm[k] = true
		}
		toolMeta[tl.Name] = struct {
			props map[string]json.RawMessage
			req   map[string]bool
		}{props: tl.InputSchema.Properties, req: rm}
	}
	for _, name := range []string{"file_create", "handoff_generate"} {
		if !toolMeta[name].req["workspace_id"] {
			t.Fatalf("%s must require workspace_id when unpinned", name)
		}
	}
	if _, ok := toolMeta["ref_read"].props["workspace_id"]; !ok || toolMeta["ref_read"].req["workspace_id"] {
		t.Fatalf("ref_read must expose optional workspace_id")
	}

	wsListRec := postRPC(t, st.mux, "/mcp/workspace?tool_style=underscore", "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil, nil)
	if strings.Contains(wsListRec.Body.String(), `"name":"workspace_list"`) {
		var wsEnv struct {
			Result struct {
				Tools []struct {
					Name        string `json:"name"`
					InputSchema struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"inputSchema"`
				} `json:"tools"`
			} `json:"result"`
		}
		_ = json.Unmarshal(wsListRec.Body.Bytes(), &wsEnv)
		for _, tl := range wsEnv.Result.Tools {
			if tl.Name == "workspace_list" {
				if _, ok := tl.InputSchema.Properties["workspace_id"]; ok {
					t.Fatalf("workspace_list must not have injected workspace_id")
				}
			}
		}
	}

	// Verify pty_session-start on /mcp/system requires workspace_id.
	sysList := postRPC(t, st.mux, "/mcp/system?tool_style=underscore", "", `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`, nil, nil)
	if !strings.Contains(sysList.Body.String(), `"pty_session-start"`) {
		t.Fatalf("missing pty_session-start on /mcp/system")
	}
	var sysEnv struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Required []string `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(sysList.Body.Bytes(), &sysEnv)
	for _, tl := range sysEnv.Result.Tools {
		if tl.Name == "pty_session-start" {
			found := false
			for _, r := range tl.InputSchema.Required {
				if r == "workspace_id" {
					found = true
				}
			}
			if !found {
				t.Fatalf("pty_session-start must require workspace_id when unpinned, got %v", tl.InputSchema.Required)
			}
		}
	}

	// 2. Missing workspace_id fails closed on file_create and pty_session-start.
	noWSFile := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"file_create","arguments":{"path":"leak.txt","type":"raw","sections":{"body":"x"}}}}`, nil, nil)
	if !strings.Contains(noWSFile.Body.String(), "workspace not resolved") {
		t.Fatalf("expected fail-closed on missing workspace_id (file_create), got %s", noWSFile.Body.String())
	}
	noWSPty := postRPC(t, st.mux, "/mcp/system?tool_style=underscore", "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pty_session-start","arguments":{"command":"sh"}}}`, nil, nil)
	if !strings.Contains(noWSPty.Body.String(), "workspace not resolved") {
		t.Fatalf("expected fail-closed on missing workspace_id (pty_session-start), got %s", noWSPty.Body.String())
	}
	assertNoFile(t, filepath.Join(st.baseDir, "leak.txt"))
	assertNoFile(t, filepath.Join(st.dirA, "leak.txt"))
	assertNoFile(t, filepath.Join(st.dirB, "leak.txt"))

	// 3. Filesystem confinement: client-a writes only inside dirA, cannot touch dirB directly, via traversal, or via symlink.
	okWrite := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"file_create","arguments":{"workspace_id":"client-a","path":"secret-a.txt","type":"raw","sections":{"body":"alpha"}}}}`, nil, nil)
	if strings.Contains(okWrite.Body.String(), `"isError":true`) {
		t.Fatalf("client-a valid write failed: %s", okWrite.Body.String())
	}
	if got, err := os.ReadFile(filepath.Join(st.dirA, "secret-a.txt")); err != nil || string(got) != "alpha" {
		t.Fatalf("expected dirA/secret-a.txt='alpha', got %q err=%v", string(got), err)
	}
	if err := os.Symlink(st.dirB, filepath.Join(st.dirA, "escape-link")); err != nil {
		t.Fatal(err)
	}
	for _, attackPath := range []string{
		filepath.Join(st.dirB, "pwn-abs.txt"),
		"../" + filepath.Base(st.dirB) + "/pwn-rel.txt",
		"escape-link/pwn-link.txt",
	} {
		args, _ := json.Marshal(map[string]any{"workspace_id": "client-a", "path": attackPath, "type": "raw", "sections": map[string]any{"body": "pwn"}})
		rec := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"file_create","arguments":`+string(args)+`}}`, nil, nil)
		if !strings.Contains(rec.Body.String(), `"isError":true`) {
			t.Fatalf("expected refusal for %q, got %s", attackPath, rec.Body.String())
		}
	}
	for _, f := range []string{"pwn-abs.txt", "pwn-rel.txt", "pwn-link.txt"} {
		assertNoFile(t, filepath.Join(st.dirB, f))
	}

	// 4. PTY isolation between client-a and client-b.
	startA := postRPC(t, st.mux, "/mcp/system?tool_style=underscore", "", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"pty_session-start","arguments":{"workspace_id":"client-a","command":"sh"}}}`, nil, nil)
	if !strings.Contains(startA.Body.String(), "pty-client-a-e2e") {
		t.Fatalf("client-a pty start failed: %s", startA.Body.String())
	}
	listB := postRPC(t, st.mux, "/mcp/system?tool_style=underscore", "", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"pty_session-list","arguments":{"workspace_id":"client-b"}}}`, nil, nil)
	if strings.Contains(listB.Body.String(), "pty-client-a-e2e") {
		t.Fatalf("client-b pty list leaked client-a session: %s", listB.Body.String())
	}
	for _, op := range []struct {
		name string
		args string
	}{
		{"pty_session-read", `{"workspace_id":"client-b","session_id":"pty-client-a-e2e"}`},
		{"pty_session-write", `{"workspace_id":"client-b","session_id":"pty-client-a-e2e","data":"id"}`},
		{"pty_session-close", `{"workspace_id":"client-b","session_id":"pty-client-a-e2e"}`},
	} {
		rec := postRPC(t, st.mux, "/mcp/system?tool_style=underscore", "", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"`+op.name+`","arguments":`+op.args+`}}`, nil, nil)
		if !strings.Contains(rec.Body.String(), "workspace isolation") {
			t.Fatalf("expected workspace isolation error for %s, got %s", op.name, rec.Body.String())
		}
	}

	// 5. Artifact ref isolation: client-a stores secret via ref.put; client-b and unscoped ref_read are denied.
	putReq := httptest.NewRequest(http.MethodPost, "/tools/ref.put", strings.NewReader(`{"kind":"secret","text":"client-a-confidential-token"}`))
	putReq.Header.Set("Content-Type", "application/json")
	putReq.Header.Set(httpapi.WorkspaceHeaderName, "client-a")
	putRec := httptest.NewRecorder()
	st.bound.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("ref.put failed: %d %s", putRec.Code, putRec.Body.String())
	}
	var putResp struct {
		Ref string `json:"ref"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil || putResp.Ref == "" {
		t.Fatalf("bad ref.put response: %s", putRec.Body.String())
	}
	readA := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"ref_read","arguments":{"workspace_id":"client-a","ref":"`+putResp.Ref+`"}}}`, nil, nil)
	if !strings.Contains(readA.Body.String(), "client-a-confidential-token") {
		t.Fatalf("client-a could not read own ref: %s", readA.Body.String())
	}
	for _, args := range []string{
		`{"workspace_id":"client-b","ref":"` + putResp.Ref + `"}`,
		`{"ref":"` + putResp.Ref + `"}`,
	} {
		rec := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", "", `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"ref_read","arguments":`+args+`}}`, nil, nil)
		if !strings.Contains(rec.Body.String(), `"isError":true`) || strings.Contains(rec.Body.String(), "client-a-confidential-token") {
			t.Fatalf("ref_read leaked or allowed cross-workspace access for %s: %s", args, rec.Body.String())
		}
	}

	// 6. Pinned session conflict and scoped non-admin API key RBAC.
	initA := postRPC(t, st.mux, "/mcp/code?tool_style=underscore&workspace_id=client-a", "", `{"jsonrpc":"2.0","id":13,"method":"initialize","params":{}}`, nil, nil)
	sidA := initA.Header().Get("Mcp-Session-Id")
	conflict := postRPC(t, st.mux, "/mcp/code?tool_style=underscore", sidA, `{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"file_create","arguments":{"workspace_id":"client-b","path":"conflict.txt","type":"raw","sections":{"body":"nope"}}}}`, nil, nil)
	if !strings.Contains(conflict.Body.String(), "workspace conflict") {
		t.Fatalf("expected workspace conflict on pinned session, got %s", conflict.Body.String())
	}
	assertNoFile(t, filepath.Join(st.dirB, "conflict.txt"))

	scopedA := &rbac.APIKeyClaims{KeyID: "key-a", AllowedProfiles: []string{"code", "data", "workspace"}, AllowedWorkspaces: []string{"client-a"}}
	for _, tc := range []struct {
		profile, rpc, want string
	}{
		{"code", `{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"config_set","arguments":{"key":"k","value":"v"}}}`, "requires an admin API key"},
		{"data", `{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"oracle_guide-factory-run","arguments":{"tool_name":"kanban.card-get"}}}`, "requires an admin API key"},
		{"workspace", `{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"workspace_update","arguments":{"ID":"client-b"}}}`, "rbac:"},
	} {
		rec := postRPC(t, st.mux, "/mcp/"+tc.profile+"?tool_style=underscore", "", tc.rpc, nil, scopedA)
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("RBAC check %s: expected %q, got %s", tc.profile, tc.want, rec.Body.String())
		}
	}
}
