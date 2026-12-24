package swarmacp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type fakeACPSession struct {
	params   NewSessionParams
	prompts  []string
	state    string
	progress string
	polls    int
	deleted  bool
}

type fakeACPServer struct {
	mu       sync.Mutex
	token    string
	seq      int
	sessions map[string]*fakeACPSession
	lastAuth string
	loseNew  bool
}

func newFakeACPServer(token string) *fakeACPServer {
	return &fakeACPServer{token: token, sessions: make(map[string]*fakeACPSession)}
}

func (f *fakeACPServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		auth := r.Header.Get("Authorization")
		f.mu.Lock()
		f.lastAuth = auth
		f.mu.Unlock()
		if auth != "Bearer "+f.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, lose := f.dispatch(req.Method, req.Params)
		if lose {
			// Simulate lost response after server created the session.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
	})
}

func (f *fakeACPServer) dispatch(method string, raw json.RawMessage) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case "initialize":
		return map[string]any{"ok": true}, false
	case "session/new":
		var p NewSessionParams
		_ = json.Unmarshal(raw, &p)
		f.seq++
		id := fmt.Sprintf("acp-s-%d", f.seq)
		f.sessions[id] = &fakeACPSession{params: p, state: "running"}
		if f.loseNew {
			return nil, true
		}
		return map[string]any{"sessionId": id}, false
	case "session/prompt":
		var p struct{ SessionID, Prompt string }
		_ = json.Unmarshal(raw, &p)
		if s := f.sessions[p.SessionID]; s != nil {
			s.prompts = append(s.prompts, p.Prompt)
		}
		return map[string]any{"promptMs": time.Now().UnixMilli()}, false
	case "session/status":
		var p struct{ SessionID string }
		_ = json.Unmarshal(raw, &p)
		s := f.sessions[p.SessionID]
		if s == nil {
			return map[string]any{"state": "failed", "message": "not found"}, false
		}
		s.polls++
		if s.polls == 1 {
			return map[string]any{"state": "running", "progress": "running tests"}, false
		}
		if s.state == "cancelled" {
			return map[string]any{"state": "interrupted"}, false
		}
		return map[string]any{"state": "succeeded"}, false
	case "session/cancel":
		var p struct{ SessionID string }
		_ = json.Unmarshal(raw, &p)
		if s := f.sessions[p.SessionID]; s != nil {
			s.state = "cancelled"
		}
		return map[string]any{"ok": true}, false
	case "session/delete":
		var p struct{ SessionID string }
		_ = json.Unmarshal(raw, &p)
		if s := f.sessions[p.SessionID]; s != nil {
			s.deleted = true
		}
		return map[string]any{"ok": true}, false
	case "session/list":
		out := make([]SessionInfo, 0, len(f.sessions))
		for id, s := range f.sessions {
			if !s.deleted {
				out = append(out, SessionInfo{ID: id, Title: s.params.Title})
			}
		}
		return map[string]any{"sessions": out}, false
	}
	return map[string]any{}, false
}

func TestACPDriver_ParallelIsolatedWorkersSSEAndReconcile(t *testing.T) {
	fake := newFakeACPServer("secret-tok-123")
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	sup := NewSupervisor(SupervisorConfig{Transport: TransportHTTP})
	sup.RegisterExternal("run-acp", Endpoint{URL: srv.URL, Token: "secret-tok-123"})

	em := swarm.NewInMemoryEmitter()
	w1ID, _ := swarm.NewWorkerID("w1")
	ch, unsub := em.Subscribe(w1ID)
	defer unsub()

	ws := NewWorkerSessions(WorkerSessionsConfig{
		Supervisor:     sup,
		Emitter:        em,
		CoreURL:        "http://127.0.0.1:6583",
		WorkspaceID:    "ukar-mcp-go",
		DefaultSandbox: "workspace-write",
		DefaultTurns:   25,
		PollInterval:   15 * time.Millisecond,
		WorkerContract: "## Worker Contract",
		MCPServers:     []MCPServerSpec{{Name: "ukar-kanban", Command: "node", Args: []string{"mcp/ukar-kanban.js"}}},
	})

	ctx := context.Background()
	s1, err := ws.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:       swarmapp.SessionTag{RunID: "run-acp", WorkerID: "w1"},
		Directory: "/tmp/wt-w1",
	})
	if err != nil {
		t.Fatalf("Create w1: %v", err)
	}
	s2, err := ws.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:       swarmapp.SessionTag{RunID: "run-acp", WorkerID: "w2"},
		Directory: "/tmp/wt-w2",
		Sandbox:   "read-only",
		MaxTurns:  10,
	})
	if err != nil {
		t.Fatalf("Create w2: %v", err)
	}

	if _, err := ws.Prompt(ctx, "run-acp", s1, "solve task 1"); err != nil {
		t.Fatalf("Prompt w1: %v", err)
	}
	end, err := ws.Await(ctx, "run-acp", s1, 0)
	if err != nil || end.Outcome != swarmapp.OutcomeSucceeded {
		t.Fatalf("Await w1: end=%+v err=%v", end, err)
	}
	select {
	case ev := <-ch:
		if ev.Kind != swarm.EventWorkerProgressed || !strings.Contains(ev.Activity.Tail, "running tests") {
			t.Fatalf("unexpected progress event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected SSE EventWorkerProgressed")
	}

	if err := ws.Abort(ctx, "run-acp", s2); err != nil {
		t.Fatalf("Abort w2: %v", err)
	}
	if err := ws.Delete(ctx, "run-acp", s2); err != nil {
		t.Fatalf("Delete w2: %v", err)
	}

	// Verify Bearer auth, isolated worktrees, MCP injection, worker contract, headers.
	fake.mu.Lock()
	if fake.lastAuth != "Bearer secret-tok-123" {
		t.Fatalf("lastAuth=%q", fake.lastAuth)
	}
	ps1 := fake.sessions[s1]
	ps2 := fake.sessions[s2]
	fake.mu.Unlock()
	if ps1.params.Cwd == ps2.params.Cwd {
		t.Fatal("workers must have isolated worktree directories")
	}
	if ps1.params.Headers["X-Ukar-Worker-ID"] != "w1" || ps1.params.Headers["X-Ukar-Workspace"] != "ukar-mcp-go" {
		t.Fatalf("missing identity headers: %+v", ps1.params.Headers)
	}
	if len(ps1.params.MCPServers) != 1 || ps1.params.MCPServers[0].Env["X-Ukar-Worker-ID"] != "w1" {
		t.Fatalf("missing scoped MCP server env: %+v", ps1.params.MCPServers)
	}
	if !strings.HasPrefix(ps1.prompts[0], "## Worker Contract") {
		t.Fatalf("prompt missing WorkerContract: %q", ps1.prompts[0])
	}
	if ps2.params.Sandbox != "read-only" || ps2.params.MaxTurns != 10 {
		t.Fatalf("sandbox/maxTurns not propagated: %+v", ps2.params)
	}

	// Simulate lost answer on session/new and verify reconciliation via Find.
	fake.mu.Lock()
	fake.loseNew = true
	fake.mu.Unlock()
	lostTag := swarmapp.SessionTag{RunID: "run-acp", WorkerID: "w-lost"}
	_, err = ws.Create(ctx, swarmapp.OpenSessionRequest{Tag: lostTag, Directory: "/tmp/wt-lost"})
	if !errors.Is(err, swarmapp.ErrSessionAnswerLost) {
		t.Fatalf("want ErrSessionAnswerLost, got %v", err)
	}
	found, err := ws.Find(ctx, "run-acp", lostTag)
	if err != nil || len(found) != 1 {
		t.Fatalf("Find lost session: found=%v err=%v", found, err)
	}
	if err := sup.StopBackend(ctx, "run-acp", swarm.RuntimeACP); err != nil {
		t.Fatalf("StopBackend: %v", err)
	}
}

func TestACPClient_StdioTransportRoundTrip(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	defer c2sR.Close()
	defer c2sW.Close()
	defer s2cR.Close()
	defer s2cW.Close()

	go func() {
		dec := json.NewDecoder(c2sR)
		enc := json.NewEncoder(s2cW)
		var req map[string]any
		if err := dec.Decode(&req); err == nil {
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req["id"], "result": map[string]any{"sessionId": "stdio-1"}})
		}
	}()

	cli := NewStdioClient(s2cR, c2sW)
	sid, err := cli.NewSession(context.Background(), NewSessionParams{Cwd: "/tmp/wt-stdio", Title: "ukar:r:w"})
	if err != nil || sid != "stdio-1" {
		t.Fatalf("stdio NewSession: sid=%q err=%v", sid, err)
	}
}
