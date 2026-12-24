package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The guard must cover every route that can open, read or type into a terminal: the PTY tools used by MCP
// servers, the browser terminal page and its API, and the new console terminal API.
func TestGuardTerminalRoutes_CoversEveryRouteThatReachesATerminal(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := guardTerminalRoutes(next, "127.0.0.1:6583")

	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/tools/pty.session-start", http.StatusForbidden},
		{http.MethodPost, "/tools/pty.session-write", http.StatusForbidden},
		{http.MethodPost, "/tools/pty.session-read", http.StatusForbidden},
		{http.MethodPost, "/tools/pty.session-list", http.StatusForbidden},
		{http.MethodPost, "/tools/pty.session-close", http.StatusForbidden},
		{http.MethodGet, "/ui/pty", http.StatusForbidden},
		{http.MethodGet, "/ui/pty/0f8fad5b-d9cb-469f-a165-70867728950e/stream", http.StatusForbidden},
		{http.MethodPost, "/ui/api/pty/sessions", http.StatusForbidden},
		{http.MethodDelete, "/ui/api/pty/sessions/0f8fad5b", http.StatusForbidden},
		{http.MethodPost, "/tools/terminal.session-start", http.StatusForbidden},
		{http.MethodGet, "/tools/terminal.session-stream", http.StatusForbidden},
		// not terminals: left alone
		{http.MethodPost, "/tools/kanban.card-list", http.StatusOK},
		{http.MethodGet, "/web/", http.StatusOK},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
		req.Host = "rebinding.example:6583" // a DNS-rebinding page: attacker's name, loopback address
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s from a foreign host -> %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

func TestGuardTerminalRoutes_TheConsoleItselfStillWorks(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := guardTerminalRoutes(next, "127.0.0.1:6583")

	req := httptest.NewRequest(http.MethodPost, "/tools/terminal.session-start", strings.NewReader("{}"))
	req.Host = "127.0.0.1:6583"
	req.Header.Set("Origin", "http://127.0.0.1:6583")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("the console's own request -> %d, want 200", rec.Code)
	}
}
