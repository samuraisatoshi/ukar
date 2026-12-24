package runbookforgehttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeObserver struct {
	called chan [3]string // workspaceID, occurrenceID, command
}

func (f *fakeObserver) Observe(_ context.Context, ws, occ, cmd string) {
	f.called <- [3]string{ws, occ, cmd}
}

type fakeResolver struct {
	wsID string
	ok   bool
}

func (f fakeResolver) ResolveWorkspaceID(_ context.Context, _ string) (string, bool) {
	return f.wsID, f.ok
}

func postObserve(t *testing.T, h *RunbookforgeHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/tools/runbookforge.observe", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	h.handleObserve(rec, req)
	return rec
}

func TestObserve_ResolvedCwd_CallsDetector(t *testing.T) {
	obs := &fakeObserver{called: make(chan [3]string, 1)}
	h := NewRunbookforgeHandlers(nil).WithObserver(obs, fakeResolver{wsID: "WS", ok: true})
	rec := postObserve(t, h, map[string]any{"command": "python3 -c 'a; b; c'", "cwd": "/repo", "occurrence_id": "occ-1"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	select {
	case got := <-obs.called:
		if got[0] != "WS" || got[1] != "occ-1" || got[2] == "" {
			t.Errorf("Observe args = %v, want ws=WS occ=occ-1 cmd!=empty", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("detector was not called for a resolved cwd")
	}
}

func TestObserve_UnresolvedCwd_Discarded(t *testing.T) {
	obs := &fakeObserver{called: make(chan [3]string, 1)}
	h := NewRunbookforgeHandlers(nil).WithObserver(obs, fakeResolver{ok: false})
	rec := postObserve(t, h, map[string]any{"command": "python3 -c 'x; y'", "cwd": "/other"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	select {
	case <-obs.called:
		t.Fatal("detector must NOT be called when cwd is not in a known workspace")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestObserve_EmptyCommand_Discarded(t *testing.T) {
	obs := &fakeObserver{called: make(chan [3]string, 1)}
	h := NewRunbookforgeHandlers(nil).WithObserver(obs, fakeResolver{wsID: "WS", ok: true})
	rec := postObserve(t, h, map[string]any{"cwd": "/repo"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	select {
	case <-obs.called:
		t.Fatal("empty command must not call the detector")
	case <-time.After(300 * time.Millisecond):
	}
}
