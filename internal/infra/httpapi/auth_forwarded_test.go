package httpapi

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Loopback bypass behind a proxy (CD-SEC-LOOPBACK-PROXY-BYPASS). Each request comes from a loopback RemoteAddr.

var loopbackAddrs = []string{"127.0.0.1:1234", "[::1]:1234"}

func TestForwardingHeadersArePinned(t *testing.T) {
	want := []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip",
		"Cf-Connecting-Ip", "True-Client-Ip"}
	if !reflect.DeepEqual(forwardingHeaders, want) {
		t.Fatalf("forwarding headers changed: %v", forwardingHeaders)
	}
}

func proxyStack(token string, opts ...Option) http.Handler {
	sessions := NewSessionStore(newTestClockNow())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /auth/login", LoginHandler(token, sessions))
	mux.HandleFunc("/tools/thing", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return RequireToken(token, append(opts, WithSessions(sessions))...)(mux)
}

func newTestClockNow() func() time.Time {
	return (&testClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}).now
}

func serve(h http.Handler, method, path, remote, body string, set func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remote
	if set != nil {
		set(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func header(k, v string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(k, v) }
}

func TestForwardedLoopbackRequestNeedsAuth(t *testing.T) {
	h := proxyStack("tok")
	for _, remote := range loopbackAddrs {
		if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", nil); rec.Code != http.StatusOK {
			t.Errorf("%s, no header: got %d, want 200 (local MCP bypass)", remote, rec.Code)
		}
		for _, name := range forwardingHeaders {
			for _, value := range []string{"203.0.113.9", ""} {
				if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", header(name, value)); rec.Code != http.StatusUnauthorized {
					t.Errorf("%s, %s=%q, no auth: got %d, want 401", remote, name, value, rec.Code)
				}
			}
			bearer := func(r *http.Request) { header(name, "x")(r); r.Header.Set("Authorization", "Bearer tok") }
			if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", bearer); rec.Code != http.StatusOK {
				t.Errorf("%s, %s and a good Bearer: got %d, want 200", remote, name, rec.Code)
			}
		}
	}
}

func TestConsoleLoginWorksBehindAProxy(t *testing.T) {
	h := proxyStack("tok")
	fwd := header("X-Forwarded-For", "203.0.113.9")
	rec := serve(h, http.MethodPost, "/auth/login", "127.0.0.1:1", `{"token":"tok"}`, fwd)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login behind a proxy: got %d", rec.Code)
	}
	var sess, csrf *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookie {
			sess = c
		} else if c.Name == CSRFCookie {
			csrf = c
		}
	}
	if sess == nil || csrf == nil {
		t.Fatal("login set no cookies")
	}
	withSess := func(csrfValue string) func(*http.Request) {
		return func(r *http.Request) {
			fwd(r)
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: sess.Value})
			if csrfValue != "" {
				r.Header.Set(CSRFHeader, csrfValue)
			}
		}
	}
	if rec := serve(h, http.MethodGet, "/tools/thing", "127.0.0.1:1", "", withSess("")); rec.Code != http.StatusOK {
		t.Errorf("GET with the cookie behind a proxy: got %d", rec.Code)
	}
	if rec := serve(h, http.MethodPost, "/tools/thing", "127.0.0.1:1", "", withSess("")); rec.Code != http.StatusForbidden {
		t.Errorf("POST with the cookie and no CSRF behind a proxy: got %d, want 403", rec.Code)
	}
	if rec := serve(h, http.MethodPost, "/tools/thing", "127.0.0.1:1", "", withSess(csrf.Value)); rec.Code != http.StatusOK {
		t.Errorf("POST with the cookie and CSRF behind a proxy: got %d", rec.Code)
	}
}

func TestEmptyTokenRefusesForwardedRequests(t *testing.T) {
	h := proxyStack("")
	for _, remote := range loopbackAddrs {
		if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", nil); rec.Code != http.StatusOK {
			t.Errorf("%s, empty token, no header: got %d, want 200 (dev mode)", remote, rec.Code)
		}
		for _, name := range forwardingHeaders {
			rec := serve(h, http.MethodGet, "/tools/thing", remote, "", header(name, ""))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "UKAR_API_TOKEN") {
				t.Errorf("%s, empty token, %s: got %d %q, want 403 naming UKAR_API_TOKEN", remote, name, rec.Code, rec.Body.String())
			}
		}
		if rec := serve(h, http.MethodGet, "/health", remote, "", header("X-Forwarded-For", "x")); rec.Code != http.StatusOK {
			t.Errorf("%s, empty token, forwarded /health: got %d, want 200", remote, rec.Code)
		}
	}
}

func TestWithoutLoopbackBypassChecksLoopback(t *testing.T) {
	h := proxyStack("tok", WithoutLoopbackBypass())
	for _, remote := range loopbackAddrs {
		if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s, bypass off, no auth: got %d, want 401", remote, rec.Code)
		}
		if rec := serve(h, http.MethodGet, "/tools/thing", remote, "", header("Authorization", "Bearer tok")); rec.Code != http.StatusOK {
			t.Errorf("%s, bypass off, good Bearer: got %d, want 200", remote, rec.Code)
		}
		if rec := serve(h, http.MethodGet, "/health", remote, "", nil); rec.Code != http.StatusOK {
			t.Errorf("%s, bypass off, /health: got %d, want 200", remote, rec.Code)
		}
	}
}

func TestLoopbackBypassOptions(t *testing.T) {
	cases := []struct {
		value, token string
		wantOpts     int
		wantErr      bool
	}{
		{"", "tok", 0, false},
		{"on", "", 0, false},
		{"off", "tok", 1, false},
		{"off", "", 0, true},
		{"Off", "tok", 0, true},
		{"false", "tok", 0, true},
	}
	for _, c := range cases {
		opts, err := LoopbackBypassOptions(c.value, c.token)
		if (err != nil) != c.wantErr || len(opts) != c.wantOpts {
			t.Errorf("LoopbackBypassOptions(%q, token set=%v): got %d opts, err %v", c.value, c.token != "", len(opts), err)
		}
	}
	if opts, _ := LoopbackBypassOptions("off", "tok"); len(opts) == 1 {
		var cfg authConfig
		opts[0](&cfg)
		if !cfg.noLoopbackBypass {
			t.Error("off must turn off the loopback bypass")
		}
	}
}
