package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Same-console guard (CD-WEB-MC-TERMINAL-PANEL). A terminal is code execution as the user, so every route that
// can open, read or type into one must refuse anything that is not the user's own console: another website,
// another browser tab, another local dev server, or a DNS-rebinding page whose name resolves to 127.0.0.1.

var terminalGuardPrefixes = []string{"/tools/terminal.", "/tools/pty.", "/ui/pty", "/ui/api/pty"}

type guardCase struct {
	name      string
	method    string
	path      string
	host      string
	origin    string
	fetchSite string
	want      int
}

func runGuardCase(t *testing.T, h http.Handler, c guardCase) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
	req.Host = c.host
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	if c.fetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", c.fetchSite)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != c.want {
		t.Errorf("%s: %s %s host=%q origin=%q site=%q -> %d, want %d (body %s)", c.name, c.method, c.path, c.host, c.origin, c.fetchSite, rec.Code, c.want, rec.Body.String())
	}
	return rec
}

func TestConsoleGuard_RefusesEverythingButTheUsersOwnConsole(t *testing.T) {
	reached := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached++
		w.WriteHeader(http.StatusOK)
	})
	h := NewConsoleGuard(next, ConsoleGuardConfig{Addr: "127.0.0.1:6583", ProtectedPrefixes: terminalGuardPrefixes})

	allowed := []guardCase{
		{"console on the loopback address", "POST", "/tools/terminal.session-start", "127.0.0.1:6583", "http://127.0.0.1:6583", "same-origin", 200},
		{"console on the localhost name", "POST", "/tools/terminal.session-input", "localhost:6583", "http://localhost:6583", "same-origin", 200},
		{"console on the IPv6 loopback", "POST", "/tools/terminal.session-resize", "[::1]:6583", "http://[::1]:6583", "same-origin", 200},
		{"host name is case-insensitive", "POST", "/tools/terminal.session-start", "LOCALHOST:6583", "http://localhost:6583", "same-origin", 200},
		{"MCP or CLI client that sends no browser headers", "POST", "/tools/pty.session-write", "127.0.0.1:6583", "", "", 200},
		{"user navigates to the terminal page", "GET", "/ui/pty", "127.0.0.1:6583", "", "none", 200},
		{"stream opened by the console", "GET", "/tools/terminal.session-stream", "127.0.0.1:6583", "", "same-origin", 200},
		{"routes the guard does not protect are untouched", "POST", "/tools/kanban.card-list", "evil.example:6583", "http://evil.example", "cross-site", 200},
	}
	for _, c := range allowed {
		runGuardCase(t, h, c)
	}
	wantReached := len(allowed)
	if reached != wantReached {
		t.Fatalf("allowed requests reached the handler %d times, want %d", reached, wantReached)
	}

	refused := []guardCase{
		{"DNS rebinding: attacker name resolving to 127.0.0.1", "POST", "/tools/pty.session-start", "evil.example:6583", "http://evil.example:6583", "same-origin", 403},
		{"DNS rebinding on a stream with no origin header", "GET", "/ui/pty/abc/stream", "evil.example:6583", "", "", 403},
		{"DNS rebinding with an attacker-controlled IP literal", "POST", "/tools/terminal.session-input", "203.0.113.7:6583", "http://203.0.113.7:6583", "same-origin", 403},
		{"cross-site form post (a simple request, no preflight)", "POST", "/ui/api/pty/sessions", "127.0.0.1:6583", "https://evil.example", "cross-site", 403},
		{"another local dev server on the same site", "POST", "/tools/terminal.session-input", "localhost:6583", "http://localhost:3000", "same-site", 403},
		{"opaque origin (sandboxed iframe, file page)", "POST", "/tools/terminal.session-start", "127.0.0.1:6583", "null", "cross-site", 403},
		{"cross-site GET with no origin header (img or script tag)", "GET", "/ui/pty", "127.0.0.1:6583", "", "cross-site", 403},
		{"same-site GET with no origin header", "GET", "/tools/terminal.session-stream", "localhost:6583", "", "same-site", 403},
		{"cross-site event stream", "GET", "/tools/terminal.session-stream", "127.0.0.1:6583", "http://evil.example", "cross-site", 403},
		{"right host, wrong port", "POST", "/tools/terminal.session-start", "127.0.0.1:9999", "http://127.0.0.1:9999", "same-origin", 403},
		{"origin of another scheme and host that merely contains the console name", "POST", "/tools/terminal.session-start", "127.0.0.1:6583", "http://127.0.0.1:6583.evil.example", "cross-site", 403},
	}
	for _, c := range refused {
		rec := runGuardCase(t, h, c)
		if rec.Code == 403 {
			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error == "" {
				t.Errorf("%s: refusal must be a JSON error, got %q (%v)", c.name, rec.Body.String(), err)
			}
		}
	}
	if reached != wantReached {
		t.Fatalf("a refused request reached the handler: %d calls, want %d", reached, wantReached)
	}
}

func TestConsoleGuard_ExtraHostsAreOptIn(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	cfg := ConsoleGuardConfig{Addr: "127.0.0.1:6583", ExtraHosts: []string{"mac-studio.local"}, ProtectedPrefixes: terminalGuardPrefixes}
	h := NewConsoleGuard(next, cfg)

	runGuardCase(t, h, guardCase{"configured extra host", "POST", "/tools/terminal.session-start", "mac-studio.local:6583", "http://mac-studio.local:6583", "same-origin", 200})
	runGuardCase(t, h, guardCase{"configured bare tailnet host", "POST", "/tools/terminal.session-start", "mac-studio.local", "https://mac-studio.local", "same-origin", 200})
	runGuardCase(t, h, guardCase{"portless loopback still rejected", "POST", "/tools/terminal.session-start", "localhost", "https://localhost", "same-origin", 403})
	runGuardCase(t, h, guardCase{"a host nobody configured", "POST", "/tools/terminal.session-start", "other.local:6583", "http://other.local:6583", "same-origin", 403})
	runGuardCase(t, h, guardCase{"unlisted bare host", "POST", "/tools/terminal.session-start", "evil.ts.net", "https://evil.ts.net", "same-origin", 403})
}

func TestConsoleGuardHostsFromEnv(t *testing.T) {
	t.Setenv("UKAR_CONSOLE_ALLOWED_HOSTS", " mac-studio.local , ,build.ukar.example ")
	cfg := ConsoleGuardConfigFromEnv("127.0.0.1:6583", terminalGuardPrefixes)
	if got := strings.Join(cfg.ExtraHosts, ","); got != "mac-studio.local,build.ukar.example" {
		t.Fatalf("ExtraHosts = %q, want the two configured names trimmed and blanks dropped", got)
	}
	if cfg.Addr != "127.0.0.1:6583" || len(cfg.ProtectedPrefixes) != len(terminalGuardPrefixes) {
		t.Fatalf("address and prefixes must be carried through, got %+v", cfg)
	}
}

// ukar-core also serves the same handler over a Unix domain socket for local peers with kernel-verified
// credentials. A browser cannot open a Unix socket and the Host header there is whatever the client library sets,
// so those peers are not subject to the browser checks; a TCP peer with the same headers still is.
func TestConsoleGuard_UnixSocketPeersAreNotBrowsers(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := NewConsoleGuard(next, ConsoleGuardConfig{Addr: "127.0.0.1:6583", ProtectedPrefixes: terminalGuardPrefixes})

	for remote, want := range map[string]int{
		"@":               http.StatusOK,        // unnamed Unix socket client
		"":                http.StatusOK,        // some Unix socket clients report no address
		"127.0.0.1:50321": http.StatusForbidden, // TCP loopback peer with a foreign Host
	} {
		req := httptest.NewRequest(http.MethodPost, "/tools/pty.session-start", strings.NewReader("{}"))
		req.Host = "unix"
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("peer %q with Host %q -> %d, want %d", remote, req.Host, rec.Code, want)
		}
	}
}
