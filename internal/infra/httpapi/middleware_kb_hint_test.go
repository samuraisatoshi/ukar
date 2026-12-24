package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ─── isMutatingTool ──────────────────────────────────────────────────────────

func TestIsMutatingTool(t *testing.T) {
	mutating := []string{
		"/tools/file_edit-symbol",
		"/tools/file_write-section",
		"/tools/file_create",
		"/tools/system_bash",
		"/tools/file_delete",
		"/tools/file_append-section",
	}
	for _, p := range mutating {
		if !isMutatingTool(p) {
			t.Errorf("isMutatingTool(%q) = false, want true", p)
		}
	}

	readOnly := []string{
		"/tools/file_read",
		"/tools/file_read-section",
		"/tools/kanban_card-list",
		"/tools/workspace_kb-search",
		"/tools/rag_oracle-search",
	}
	for _, p := range readOnly {
		if isMutatingTool(p) {
			t.Errorf("isMutatingTool(%q) = true, want false", p)
		}
	}
}

// ─── toolNameFromPath ────────────────────────────────────────────────────────

func TestToolNameFromPath(t *testing.T) {
	cases := []struct{ path, want string }{
		{"/tools/file_edit-symbol", "file_edit-symbol"},
		{"/tools/system_bash", "system_bash"},
		{"tools/file_write-section", "file_write-section"},
		{"bare", "bare"},
		{"", ""},
	}
	for _, c := range cases {
		if got := toolNameFromPath(c.path); got != c.want {
			t.Errorf("toolNameFromPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// ─── recordCall ──────────────────────────────────────────────────────────────

func newTestMiddleware() *KBHintMiddleware {
	return &KBHintMiddleware{
		sessions: make(map[string]map[string]*callEntry),
	}
}

func TestRecordCall_BelowThreshold(t *testing.T) {
	m := newTestMiddleware()
	for i := 0; i < repetitionThreshold-1; i++ {
		if triggered := m.recordCall("sess1", "/tools/file_edit"); triggered {
			t.Errorf("call %d: triggered before threshold", i+1)
		}
	}
}

func TestRecordCall_AtThreshold(t *testing.T) {
	m := newTestMiddleware()
	var triggered bool
	for i := 0; i < repetitionThreshold; i++ {
		triggered = m.recordCall("sess1", "/tools/file_edit")
	}
	if !triggered {
		t.Error("expected trigger at threshold, got false")
	}
}

func TestRecordCall_AboveThreshold_NoRetrigger(t *testing.T) {
	m := newTestMiddleware()
	for i := 0; i < repetitionThreshold; i++ {
		m.recordCall("sess1", "/tools/file_edit")
	}
	// 4th call — already past threshold, should not retrigger
	if m.recordCall("sess1", "/tools/file_edit") {
		t.Error("expected no retrigger above threshold")
	}
}

func TestRecordCall_IndependentSessions(t *testing.T) {
	m := newTestMiddleware()
	// Session A reaches threshold
	for i := 0; i < repetitionThreshold; i++ {
		m.recordCall("sessA", "/tools/file_edit")
	}
	// Session B is independent — should start fresh
	if m.recordCall("sessB", "/tools/file_edit") {
		t.Error("session B triggered on first call")
	}
}

func TestRecordCall_WindowExpiration(t *testing.T) {
	m := newTestMiddleware()
	// Manually inject an entry with firstSeen in the past to simulate expiry
	m.mu.Lock()
	m.sessions["sess1"] = map[string]*callEntry{
		"/tools/file_edit": {count: repetitionThreshold - 1, firstSeen: time.Now().Add(-(repetitionWindow + time.Second))},
	}
	m.mu.Unlock()

	// Next call should reset the window (count=1) — not trigger
	if m.recordCall("sess1", "/tools/file_edit") {
		t.Error("expected reset after window expiry, got trigger")
	}
	m.mu.Lock()
	entry := m.sessions["sess1"]["/tools/file_edit"]
	m.mu.Unlock()
	if entry.count != 1 {
		t.Errorf("expected count=1 after reset, got %d", entry.count)
	}
}

// ─── ServeHTTP routing (no RAG — hint always nil so body passes through) ─────

func TestServeHTTP_GetPassthrough(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`)) //nolint:errcheck
	})
	m := &KBHintMiddleware{next: inner, sessions: make(map[string]map[string]*callEntry)}

	req := httptest.NewRequest(http.MethodGet, "/tools/file_read", nil)
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("want 200, got %d", rr.Code)
	}
}

func TestServeHTTP_200_NoSessionHeader_NoHint(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result":"ok"}`)) //nolint:errcheck
	})
	m := &KBHintMiddleware{next: inner, sessions: make(map[string]map[string]*callEntry)}

	req := httptest.NewRequest(http.MethodPost, "/tools/file_edit-symbol", strings.NewReader(`{}`))
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, req)

	body := rr.Body.String()
	if strings.Contains(body, "kb_hint") {
		t.Errorf("expected no kb_hint without session header, got: %s", body)
	}
}

func TestServeHTTP_200_MutatingTool_BelowThreshold_NoHint(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result":"ok"}`)) //nolint:errcheck
	})
	m := &KBHintMiddleware{next: inner, sessions: make(map[string]map[string]*callEntry)}

	for i := 0; i < repetitionThreshold-1; i++ {
		req := httptest.NewRequest(http.MethodPost, "/tools/file_edit-symbol", strings.NewReader(`{}`))
		req.Header.Set("X-Ukar-Session-ID", "test-session")
		rr := httptest.NewRecorder()
		m.ServeHTTP(rr, req)
		if strings.Contains(rr.Body.String(), "kb_hint") {
			t.Errorf("call %d: unexpected kb_hint below threshold", i+1)
		}
	}
}

func TestServeHTTP_400_NoPatterns_NoHint(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"bad request"}`)) //nolint:errcheck
	})
	// No patterns → matchPattern always returns ""; no RAG call → no hint
	m := &KBHintMiddleware{next: inner, patterns: nil, sessions: make(map[string]map[string]*callEntry)}

	req := httptest.NewRequest(http.MethodPost, "/tools/kanban_card-move", strings.NewReader(`{}`))
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "kb_hint") {
		t.Errorf("unexpected kb_hint with no patterns")
	}
}
