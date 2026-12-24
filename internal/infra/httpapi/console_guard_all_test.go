package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Whole-API guard (CD-SEC-LOOPBACK-API-HOST-ORIGIN-GUARD): ProtectAll refuses every route to foreign callers except
// the few listed below. Rationale: vault 11-Domain-Reference/Loopback-API-Guard.md.

var (
	allGuardOpen         = []string{"/health"}
	allGuardPageExact    = []string{"/", "/web"}
	allGuardPagePrefixes = []string{"/web/"}
)

func newAllGuard(reached *int, extraHosts ...string) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*reached++
		w.WriteHeader(http.StatusOK)
	})
	return NewConsoleGuard(next, ConsoleGuardConfig{
		Addr:         "127.0.0.1:6583",
		ExtraHosts:   extraHosts,
		ProtectAll:   true,
		OpenPaths:    allGuardOpen,
		PageExact:    allGuardPageExact,
		PagePrefixes: allGuardPagePrefixes,
	})
}

type allCase struct {
	name   string
	method string
	path   string
	host   string
	header map[string]string
	want   int
}

func runAll(t *testing.T, h http.Handler, c allCase) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
	req.Host = c.host
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != c.want {
		t.Errorf("%s: %s %s host=%q headers=%v -> %d, want %d (body %s)", c.name, c.method, c.path, c.host, c.header, rec.Code, c.want, rec.Body.String())
	}
	return rec
}

// One representative route per class of endpoint, plus a route that does not exist yet.
var allGuardRoutes = map[string]string{
	"read":        "/tools/kanban.card-list",
	"write":       "/tools/vault.write-section",
	"execute":     "/tools/system.bash",
	"credentials": "/tools/credential.status",
	"console API": "/ui/api/credentials/store",
	"stream":      "/a2a/stream",
	"future":      "/tools/a.route-added-next-year",
}

func TestConsoleGuardProtectAll_RefusesEveryClassOfEndpointToForeignCallers(t *testing.T) {
	reached := 0
	h := newAllGuard(&reached)

	attacks := []struct {
		name   string
		method string
		host   string
		header map[string]string
	}{
		{"DNS rebinding: attacker name resolving to 127.0.0.1", "POST", "evil.example:6583", map[string]string{"Origin": "http://evil.example:6583", "Sec-Fetch-Site": "same-origin"}},
		{"DNS rebinding with an attacker-controlled IP literal", "POST", "203.0.113.7:6583", map[string]string{"Origin": "http://203.0.113.7:6583", "Sec-Fetch-Site": "same-origin"}},
		{"cross-site POST sent as plain text (a simple request, no preflight)", "POST", "127.0.0.1:6583", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain"}},
		{"another local dev server on the same site", "POST", "localhost:6583", map[string]string{"Origin": "http://localhost:3000", "Sec-Fetch-Site": "same-site"}},
		{"opaque origin (sandboxed iframe, file page)", "POST", "127.0.0.1:6583", map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}},
		{"cross-site GET with no origin header (img or script tag)", "GET", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "script"}},
		{"cross-site fetch", "GET", "127.0.0.1:6583", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}},
		{"a link click is not a way into the API", "GET", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}},
		{"right host, wrong port", "POST", "127.0.0.1:9999", map[string]string{"Origin": "http://127.0.0.1:9999", "Sec-Fetch-Site": "same-origin"}},
	}
	for class, path := range allGuardRoutes {
		for _, a := range attacks {
			runAll(t, h, allCase{class + ": " + a.name, a.method, path, a.host, a.header, http.StatusForbidden})
		}
	}
	if reached != 0 {
		t.Fatalf("a foreign request reached a handler %d times, want 0", reached)
	}
}

func TestConsoleGuardProtectAll_LetsTheUsersOwnCallersThrough(t *testing.T) {
	reached := 0
	h := newAllGuard(&reached, "mac-studio.local")

	callers := []struct {
		name   string
		method string
		host   string
		header map[string]string
	}{
		{"console on the loopback address", "POST", "127.0.0.1:6583", map[string]string{"Origin": "http://127.0.0.1:6583", "Sec-Fetch-Site": "same-origin"}},
		{"console on the localhost name", "POST", "localhost:6583", map[string]string{"Origin": "http://localhost:6583", "Sec-Fetch-Site": "same-origin"}},
		{"console on the IPv6 loopback", "POST", "[::1]:6583", map[string]string{"Origin": "http://[::1]:6583", "Sec-Fetch-Site": "same-origin"}},
		{"console reached through a host name the owner configured", "POST", "mac-studio.local:6583", map[string]string{"Origin": "http://mac-studio.local:6583", "Sec-Fetch-Site": "same-origin"}},
		{"MCP server, hook or CLI: no browser headers at all", "POST", "127.0.0.1:6583", nil},
		{"the user types the address", "GET", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "none"}},
		{"event stream opened by the console", "GET", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"}},
	}
	want := 0
	for _, path := range allGuardRoutes {
		for _, c := range callers {
			runAll(t, h, allCase{c.name, c.method, path, c.host, c.header, http.StatusOK})
			want++
		}
	}
	if reached != want {
		t.Fatalf("the user's own callers reached the handler %d times, want %d", reached, want)
	}

	runAll(t, h, allCase{"a host nobody configured", "POST", "/tools/system.bash", "other.local:6583", map[string]string{"Origin": "http://other.local:6583", "Sec-Fetch-Site": "same-origin"}, http.StatusForbidden})
}

func TestConsoleGuardProtectAll_TheLivenessProbeIsOpen(t *testing.T) {
	reached := 0
	h := newAllGuard(&reached)
	for _, c := range []allCase{
		{"probe from any host", "GET", "/health", "evil.example:6583", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusOK},
		{"probe with no headers", "GET", "/health", "127.0.0.1:6583", nil, http.StatusOK},
		{"only the exact path is open", "GET", "/health/details", "evil.example:6583", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
	} {
		runAll(t, h, c)
	}
	if reached != 2 {
		t.Fatalf("reached %d times, want 2", reached)
	}
}

// The console page carries the API token when one is configured, so a rebinding page must not be able to read it,
// yet a link to the console from another site (a click) must still open it.
func TestConsoleGuardProtectAll_ConsolePagesKeepTheHostCheckAndAcceptAClick(t *testing.T) {
	reached := 0
	h := newAllGuard(&reached)
	click := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}

	allowed := []allCase{
		{"user opens the console", "GET", "/web/", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, http.StatusOK},
		{"a link from another site opens the console", "GET", "/web/", "127.0.0.1:6583", click, http.StatusOK},
		{"a link to a deep console page", "GET", "/web/board/CD-1", "localhost:6583", click, http.StatusOK},
		{"a link to the bare address", "GET", "/", "127.0.0.1:6583", click, http.StatusOK},
		{"a link to /web", "GET", "/web", "127.0.0.1:6583", click, http.StatusOK},
		{"console asset loaded by the console", "GET", "/web/assets/app.js", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "script"}, http.StatusOK},
		{"HEAD of the console page", "HEAD", "/web/", "127.0.0.1:6583", click, http.StatusOK},
	}
	for _, c := range allowed {
		runAll(t, h, c)
	}
	if reached != len(allowed) {
		t.Fatalf("reached %d times, want %d", reached, len(allowed))
	}

	for _, c := range []allCase{
		{"DNS rebinding cannot read the page that carries the token", "GET", "/web/", "evil.example:6583", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusForbidden},
		{"DNS rebinding with a click-through label is still refused", "GET", "/web/", "evil.example:6583", click, http.StatusForbidden},
		{"cross-site fetch of the console page", "GET", "/web/", "127.0.0.1:6583", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}, http.StatusForbidden},
		{"cross-site no-cors fetch of the console page", "GET", "/web/", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "empty"}, http.StatusForbidden},
		{"cross-site iframe of the console", "GET", "/web/", "127.0.0.1:6583", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}, http.StatusForbidden},
		{"a POST is not a page read, even to a console path", "POST", "/web/", "127.0.0.1:6583", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, http.StatusForbidden},
		{"a link click never reaches a tool endpoint", "GET", "/tools/kanban.card-list", "127.0.0.1:6583", click, http.StatusForbidden},
		{"a link click never reaches the terminal", "GET", "/ui/pty", "127.0.0.1:6583", click, http.StatusForbidden},
		{"a path that only starts like a console path", "GET", "/webhook", "127.0.0.1:6583", click, http.StatusForbidden},
		{"dot segments cannot borrow the console exemption", "GET", "/web/../tools/system.bash", "127.0.0.1:6583", click, http.StatusForbidden},
		{"repeated slashes cannot borrow it either", "GET", "/web//../tools/system.bash", "127.0.0.1:6583", click, http.StatusForbidden},
		{"only the bare address is a page, not every unmatched path", "GET", "/anything", "127.0.0.1:6583", click, http.StatusForbidden},
	} {
		runAll(t, h, c)
	}
	if reached != len(allowed) {
		t.Fatalf("a refused request reached the handler: %d calls, want %d", reached, len(allowed))
	}
}

// ukar-core also serves the same handler over a Unix domain socket for local peers with kernel-verified
// credentials, so those peers are not subject to the browser checks on any route.
func TestConsoleGuardProtectAll_UnixSocketPeersAreNotBrowsers(t *testing.T) {
	reached := 0
	h := newAllGuard(&reached)
	for remote, want := range map[string]int{
		"@":               http.StatusOK,
		"":                http.StatusOK,
		"127.0.0.1:50321": http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodPost, "/tools/system.bash", strings.NewReader("{}"))
		req.Host = "unix"
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("peer %q with Host %q -> %d, want %d", remote, req.Host, rec.Code, want)
		}
	}
}

// Without ProtectAll the guard keeps its earlier meaning: only the listed prefixes are guarded.
func TestConsoleGuard_WithoutProtectAllOnlyTheListedPrefixesAreGuarded(t *testing.T) {
	reached := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++; w.WriteHeader(http.StatusOK) })
	h := NewConsoleGuard(next, ConsoleGuardConfig{Addr: "127.0.0.1:6583", ProtectedPrefixes: []string{"/tools/terminal."}})
	foreign := map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	runAll(t, h, allCase{"listed prefix", "POST", "/tools/terminal.session-start", "127.0.0.1:6583", foreign, http.StatusForbidden})
	runAll(t, h, allCase{"unlisted route", "POST", "/tools/kanban.card-list", "127.0.0.1:6583", foreign, http.StatusOK})
	if reached != 1 {
		t.Fatalf("reached %d times, want 1", reached)
	}
}
