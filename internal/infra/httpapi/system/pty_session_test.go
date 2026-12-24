package syshttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

type fakePTYManager struct {
	sessions map[string]domainpty.PTYSession
	writes   []string
	reads    []string
	closes   []string
}

func newFakePTYManager() *fakePTYManager {
	return &fakePTYManager{sessions: make(map[string]domainpty.PTYSession)}
}

func (f *fakePTYManager) Start(_ context.Context, workspaceID, command, sessionContext, expectedResult string, ttl time.Duration) (string, error) {
	id := "pty-" + workspaceID + "-1"
	f.sessions[id] = domainpty.PTYSession{
		ID:             id,
		WorkspaceID:    workspaceID,
		Command:        command,
		Status:         domainpty.SessionStatusRunning,
		Context:        sessionContext,
		ExpectedResult: expectedResult,
		TTL:            ttl,
	}
	return id, nil
}

func (f *fakePTYManager) Write(_ context.Context, sessionID, data string) error {
	if _, ok := f.sessions[sessionID]; !ok {
		return domainpty.ErrSessionNotFound
	}
	f.writes = append(f.writes, sessionID+":"+data)
	return nil
}

func (f *fakePTYManager) Read(_ context.Context, sessionID string) (string, error) {
	if _, ok := f.sessions[sessionID]; !ok {
		return "", domainpty.ErrSessionNotFound
	}
	f.reads = append(f.reads, sessionID)
	return "ok:" + sessionID, nil
}

func (f *fakePTYManager) Get(_ context.Context, sessionID string) (*domainpty.PTYSession, error) {
	sess, ok := f.sessions[sessionID]
	if !ok {
		return nil, domainpty.ErrSessionNotFound
	}
	cp := sess
	return &cp, nil
}

func (f *fakePTYManager) Close(_ context.Context, sessionID string) error {
	if _, ok := f.sessions[sessionID]; !ok {
		return domainpty.ErrSessionNotFound
	}
	delete(f.sessions, sessionID)
	f.closes = append(f.closes, sessionID)
	return nil
}

func (f *fakePTYManager) List(_ context.Context, workspaceID string) ([]domainpty.PTYSession, error) {
	var out []domainpty.PTYSession
	for _, s := range f.sessions {
		if workspaceID == "" || strings.EqualFold(s.WorkspaceID, workspaceID) {
			out = append(out, s)
		}
	}
	return out, nil
}

func ptyPost(mux *http.ServeMux, path, ws string, body map[string]any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if ws != "" {
		req.Header.Set("X-Ukar-Workspace", ws)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestPtySessionHandlers_WorkspaceIsolation(t *testing.T) {
	mgr := newFakePTYManager()
	mux := http.NewServeMux()
	NewPtySessionHandlers(mgr, nil).Register(mux)

	// Missing X-Ukar-Workspace returns 400 on all 5 routes.
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"/tools/pty.session-start", map[string]any{"command": "sh"}},
		{"/tools/pty.session-write", map[string]any{"session_id": "x", "data": "ls"}},
		{"/tools/pty.session-read", map[string]any{"session_id": "x"}},
		{"/tools/pty.session-close", map[string]any{"session_id": "x"}},
		{"/tools/pty.session-list", map[string]any{}},
	} {
		rec := ptyPost(mux, tc.path, "", tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s without workspace: got %d, want 400 (%s)", tc.path, rec.Code, rec.Body.String())
		}
	}

	// WS-A starts a session.
	startRec := ptyPost(mux, "/tools/pty.session-start", "WS-A", map[string]any{"command": "sh"})
	if startRec.Code != http.StatusOK {
		t.Fatalf("WS-A start: %d %s", startRec.Code, startRec.Body.String())
	}
	var startResp struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &startResp); err != nil {
		t.Fatal(err)
	}
	sid := startResp.SessionID

	// WS-B cannot spoof workspace_id=WS-A on start or list.
	if rec := ptyPost(mux, "/tools/pty.session-start", "WS-B", map[string]any{"workspace_id": "WS-A", "command": "sh"}); rec.Code != http.StatusForbidden {
		t.Fatalf("WS-B spoof start: got %d, want 403", rec.Code)
	}
	if rec := ptyPost(mux, "/tools/pty.session-list", "WS-B", map[string]any{"workspace_id": "WS-A"}); rec.Code != http.StatusForbidden {
		t.Fatalf("WS-B spoof list: got %d, want 403", rec.Code)
	}

	// WS-B gets 403 attempting write/read/close on WS-A's session.
	if rec := ptyPost(mux, "/tools/pty.session-write", "WS-B", map[string]any{"session_id": sid, "data": "rm"}); rec.Code != http.StatusForbidden {
		t.Fatalf("WS-B write WS-A: got %d, want 403", rec.Code)
	}
	if rec := ptyPost(mux, "/tools/pty.session-read", "WS-B", map[string]any{"session_id": sid}); rec.Code != http.StatusForbidden {
		t.Fatalf("WS-B read WS-A: got %d, want 403", rec.Code)
	}
	if rec := ptyPost(mux, "/tools/pty.session-close", "WS-B", map[string]any{"session_id": sid}); rec.Code != http.StatusForbidden {
		t.Fatalf("WS-B close WS-A: got %d, want 403", rec.Code)
	}

	// WS-B list sees zero sessions of WS-A.
	listB := ptyPost(mux, "/tools/pty.session-list", "WS-B", map[string]any{})
	if listB.Code != http.StatusOK || strings.Contains(listB.Body.String(), sid) {
		t.Fatalf("WS-B list leaked WS-A session: %d %s", listB.Code, listB.Body.String())
	}

	// WS-A write/read/list/close succeed on its own session; repeat close is idempotent 200.
	if rec := ptyPost(mux, "/tools/pty.session-write", "WS-A", map[string]any{"session_id": sid, "data": "echo hi"}); rec.Code != http.StatusOK {
		t.Fatalf("WS-A write: %d %s", rec.Code, rec.Body.String())
	}
	if rec := ptyPost(mux, "/tools/pty.session-read", "WS-A", map[string]any{"session_id": sid}); rec.Code != http.StatusOK {
		t.Fatalf("WS-A read: %d %s", rec.Code, rec.Body.String())
	}
	listA := ptyPost(mux, "/tools/pty.session-list", "WS-A", map[string]any{})
	if listA.Code != http.StatusOK || !strings.Contains(listA.Body.String(), sid) {
		t.Fatalf("WS-A list missing own session: %d %s", listA.Code, listA.Body.String())
	}
	if rec := ptyPost(mux, "/tools/pty.session-close", "WS-A", map[string]any{"session_id": sid}); rec.Code != http.StatusOK {
		t.Fatalf("WS-A close: %d %s", rec.Code, rec.Body.String())
	}
	if rec := ptyPost(mux, "/tools/pty.session-close", "WS-A", map[string]any{"session_id": sid}); rec.Code != http.StatusOK {
		t.Fatalf("WS-A idempotent close: %d %s", rec.Code, rec.Body.String())
	}
}
