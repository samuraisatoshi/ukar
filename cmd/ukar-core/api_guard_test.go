package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// CD-SEC-LOOPBACK-API-HOST-ORIGIN-GUARD: these tests go through wrapEdge, the function main uses to compose the
// edge protections (vault 11-Domain-Reference/Loopback-API-Guard.md).

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func countingHandler(reached *int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*reached++
		w.WriteHeader(http.StatusOK)
	})
}

func serve(h http.Handler, method, path, host string, header map[string]string) int {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Host = host
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// Every class of endpoint, as the real server registers them, plus routes that do not exist yet.
var edgeRoutes = []struct{ class, method, path string }{
	{"read", http.MethodPost, "/tools/kanban.card-list"},
	{"read", http.MethodPost, "/tools/domainmap.roots-list"},
	{"write", http.MethodPost, "/tools/vault.write-section"},
	{"write", http.MethodPost, "/tools/kanban.card-move"},
	{"execute", http.MethodPost, "/tools/system.bash"},
	{"execute", http.MethodPost, "/tools/pty.session-start"},
	{"execute", http.MethodPost, "/tools/terminal.session-start"},
	{"credentials", http.MethodPost, "/tools/credential.status"},
	{"credentials", http.MethodPost, "/ui/api/credentials/store"},
	{"console API", http.MethodPatch, "/ui/api/workspaces/W1"},
	{"console API", http.MethodDelete, "/ui/api/workspaces/W1"},
	{"stream", http.MethodGet, "/a2a/stream"},
	{"discovery", http.MethodGet, "/.well-known/agent.json"},
	{"legacy console page", http.MethodGet, "/ui/dashboard"},
	{"future", http.MethodPost, "/tools/a.route-added-next-year"},
	{"future", http.MethodGet, "/anything/else"},
}

var edgeAttacks = []struct {
	name, host string
	header     map[string]string
}{
	{"DNS rebinding", "evil.example:6583", map[string]string{"Origin": "http://evil.example:6583", "Sec-Fetch-Site": "same-origin"}},
	{"cross-site POST as plain text, no preflight", "127.0.0.1:6583", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain"}},
	{"another local server", "localhost:6583", map[string]string{"Origin": "http://localhost:3000", "Sec-Fetch-Site": "same-site"}},
	{"opaque origin", "127.0.0.1:6583", map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}},
	{"cross-site image or script tag", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "script"}},
	{"link click", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
}

func TestWrapEdge_LoopbackBindRefusesEveryRouteToForeignCallers(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:6583", "localhost:6583", "[::1]:6583"} {
		reached := 0
		h := wrapEdge(countingHandler(&reached), addr, quietLogger())
		for _, r := range edgeRoutes {
			for _, a := range edgeAttacks {
				if got := serve(h, r.method, r.path, a.host, a.header); got != http.StatusForbidden {
					t.Errorf("bind %s: %s route %s %s under %q -> %d, want 403", addr, r.class, r.method, r.path, a.name, got)
				}
			}
		}
		if reached != 0 {
			t.Fatalf("bind %s: a foreign request reached a handler %d times, want 0", addr, reached)
		}
	}
}

func TestWrapEdge_TheUsersOwnCallersStillWork(t *testing.T) {
	t.Setenv("UKAR_CONSOLE_ALLOWED_HOSTS", "mac-studio.local")
	reached := 0
	h := wrapEdge(countingHandler(&reached), "127.0.0.1:6583", quietLogger())

	callers := []struct {
		name, host string
		header     map[string]string
	}{
		{"MCP server, hook or CLI: no browser headers", "127.0.0.1:6583", nil},
		{"the same through the localhost name", "localhost:6583", nil},
		{"console on the loopback address", "127.0.0.1:6583", map[string]string{"Origin": "http://127.0.0.1:6583", "Sec-Fetch-Site": "same-origin"}},
		{"console on the localhost name", "localhost:6583", map[string]string{"Origin": "http://localhost:6583", "Sec-Fetch-Site": "same-origin"}},
		{"console through a host name the owner configured", "mac-studio.local:6583", map[string]string{"Origin": "http://mac-studio.local:6583", "Sec-Fetch-Site": "same-origin"}},
	}
	want := 0
	for _, r := range edgeRoutes {
		for _, c := range callers {
			if got := serve(h, r.method, r.path, c.host, c.header); got != http.StatusOK {
				t.Errorf("%s: %s %s -> %d, want 200", c.name, r.method, r.path, got)
			}
			want++
		}
	}
	if reached != want {
		t.Fatalf("the user's own callers reached the handler %d times, want %d", reached, want)
	}

	// A Unix-socket peer (the authenticated local channel) is not a browser, whatever Host it sends.
	req := httptest.NewRequest(http.MethodPost, "/tools/system.bash", strings.NewReader("{}"))
	req.Host = "unix"
	req.RemoteAddr = "@"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Unix socket peer -> %d, want 200", rec.Code)
	}
}

// The routes a web page may reach on a loopback bind are a decision, so they are pinned to an exact set: adding to
// one of these lists fails this test until the expected set here is changed in the same review.
func TestWrapEdge_OnlyTheExplicitListIsExempt(t *testing.T) {
	if !reflect.DeepEqual(consoleOpenPaths, []string{"/health"}) {
		t.Errorf("open paths = %v, want exactly [/health]", consoleOpenPaths)
	}
	if !reflect.DeepEqual(consolePageExact, []string{"/", "/web"}) {
		t.Errorf("console page paths = %v, want exactly [/ /web]", consolePageExact)
	}
	if !reflect.DeepEqual(consolePagePrefixes, []string{"/web/"}) {
		t.Errorf("console page prefixes = %v, want exactly [/web/]", consolePagePrefixes)
	}

	reached := 0
	h := wrapEdge(countingHandler(&reached), "127.0.0.1:6583", quietLogger())
	click := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	for path, want := range map[string]int{
		"/health":       http.StatusOK,
		"/":             http.StatusOK,
		"/web":          http.StatusOK,
		"/web/":         http.StatusOK,
		"/web/board/x":  http.StatusOK,
		"/health/x":     http.StatusForbidden,
		"/webhook":      http.StatusForbidden,
		"/ui/dashboard": http.StatusForbidden,
	} {
		if got := serve(h, http.MethodGet, path, "127.0.0.1:6583", click); got != want {
			t.Errorf("a link click to %s -> %d, want %d", path, got, want)
		}
	}
	// A page read through DNS rebinding is refused, and only the liveness probe answers any host.
	for path, want := range map[string]int{"/health": http.StatusOK, "/web/": http.StatusForbidden, "/": http.StatusForbidden} {
		if got := serve(h, http.MethodGet, path, "evil.example:6583", map[string]string{"Sec-Fetch-Site": "same-origin"}); got != want {
			t.Errorf("%s from a rebinding host -> %d, want %d", path, got, want)
		}
	}
}

// Out of scope, and kept as it was: a non-loopback bind requires a token and mutual TLS, so only the terminal
// routes keep the guard there.
func TestWrapEdge_NonLoopbackBindKeepsOnlyTheTerminalGuard(t *testing.T) {
	foreign := map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	for _, addr := range []string{"0.0.0.0:6583", "192.168.1.5:6583", ":6583"} {
		reached := 0
		h := wrapEdge(countingHandler(&reached), addr, quietLogger())
		if got := serve(h, http.MethodPost, "/tools/kanban.card-list", "192.168.1.5:6583", foreign); got != http.StatusOK {
			t.Errorf("bind %s: a non-terminal route -> %d, want it untouched (200)", addr, got)
		}
		if got := serve(h, http.MethodPost, "/tools/pty.session-start", "192.168.1.5:6583", foreign); got != http.StatusForbidden {
			t.Errorf("bind %s: a terminal route -> %d, want 403", addr, got)
		}
	}
}

// The guard sits inside recovery: a refused request never reaches a handler that would panic, and a panic in an
// allowed request is turned into an error response instead of dropping the connection.
func TestWrapEdge_GuardRunsInsideRecovery(t *testing.T) {
	panics := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := wrapEdge(panics, "127.0.0.1:6583", quietLogger())

	if got := serve(h, http.MethodPost, "/tools/system.bash", "evil.example:6583", nil); got != http.StatusForbidden {
		t.Errorf("foreign request -> %d, want 403 before the handler runs", got)
	}
	if got := serve(h, http.MethodPost, "/tools/system.bash", "127.0.0.1:6583", nil); got != http.StatusInternalServerError {
		t.Errorf("a panic in an allowed request -> %d, want 500 from recovery", got)
	}
}
