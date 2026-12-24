package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Console login tests (CD-SEC-CONSOLE-LOGIN-SESSION). httptest requests come from 192.0.2.1, so they are off loopback.

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

type loginStack struct {
	h        http.Handler
	clock    *testClock
	sessions *SessionStore
	hits     map[string]int
}

func newLoginStack(token string) *loginStack {
	clock := &testClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	s := &loginStack{clock: clock, sessions: NewSessionStore(clock.now), hits: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", LoginHandler(token, s.sessions))
	mux.HandleFunc("POST /auth/logout", LogoutHandler(s.sessions))
	mux.HandleFunc("/tools/thing", func(w http.ResponseWriter, r *http.Request) {
		s.hits[r.Method]++
		w.WriteHeader(http.StatusOK)
	})
	s.h = RequireToken(token, WithSessions(s.sessions))(mux)
	return s
}

func (s *loginStack) do(method, path, body string, set func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if set != nil {
		set(req)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

// login gives the session and CSRF cookies of a right login.
func (s *loginStack) login(t *testing.T) (sess, csrf *http.Cookie) {
	t.Helper()
	rec := s.do(http.MethodPost, "/auth/login", `{"token":"tok"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login: got %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case SessionCookie:
			sess = c
		case CSRFCookie:
			csrf = c
		}
	}
	if sess == nil || csrf == nil {
		t.Fatalf("login set no session or CSRF cookie: %v", rec.Result().Cookies())
	}
	return sess, csrf
}

func withCookie(c *http.Cookie, csrf string) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		if csrf != "" {
			r.Header.Set(CSRFHeader, csrf)
		}
	}
}

func TestLoginSetsStrictCookiesAndRefusesBadTokens(t *testing.T) {
	s := newLoginStack("tok")
	sess, csrf := s.login(t)
	if !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteStrictMode || sess.Path != "/" || sess.Domain != "" {
		t.Errorf("session cookie attributes: %+v", sess)
	}
	if sess.MaxAge != int(sessionTTL/time.Second) || len(sess.Value) != 64 {
		t.Errorf("session cookie max-age %d or id length %d", sess.MaxAge, len(sess.Value))
	}
	if csrf.HttpOnly || !csrf.Secure || csrf.SameSite != http.SameSiteStrictMode || csrf.Path != "/" {
		t.Errorf("CSRF cookie attributes: %+v", csrf)
	}
	for _, body := range []string{`{"token":"bad"}`, `{"token":""}`, `{}`, `not json`} {
		rec := s.do(http.MethodPost, "/auth/login", body, nil)
		if rec.Code == http.StatusNoContent || len(rec.Result().Cookies()) != 0 {
			t.Errorf("login body %q: got %d with cookies %v", body, rec.Code, rec.Result().Cookies())
		}
	}
}

func TestLoginRefusesWhenNoTokenIsSet(t *testing.T) {
	rec := httptest.NewRecorder()
	LoginHandler("", NewSessionStore(time.Now))(rec, httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"token":""}`)))
	if rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("empty configured token: got %d with cookies %v", rec.Code, rec.Result().Cookies())
	}
}

func TestSessionCookieAndCSRF(t *testing.T) {
	s := newLoginStack("tok")
	sess, csrf := s.login(t)
	cases := []struct {
		name, method string
		set          func(*http.Request)
		want         int
	}{
		{"GET with the cookie", http.MethodGet, withCookie(sess, ""), http.StatusOK},
		{"POST with the cookie and no CSRF", http.MethodPost, withCookie(sess, ""), http.StatusForbidden},
		{"POST with the cookie and a wrong CSRF", http.MethodPost, withCookie(sess, strings.Repeat("0", 64)), http.StatusForbidden},
		{"DELETE with the cookie and no CSRF", http.MethodDelete, withCookie(sess, ""), http.StatusForbidden},
		{"POST with the cookie and the right CSRF", http.MethodPost, withCookie(sess, csrf.Value), http.StatusOK},
		{"POST with Bearer and no CSRF", http.MethodPost, func(r *http.Request) { r.Header.Set("Authorization", "Bearer tok") }, http.StatusOK},
		{"bad Bearer never falls back to a good cookie", http.MethodGet, func(r *http.Request) {
			withCookie(sess, csrf.Value)(r)
			r.Header.Set("Authorization", "Bearer bad")
		}, http.StatusUnauthorized},
		{"an unknown session id", http.MethodGet, withCookie(&http.Cookie{Name: SessionCookie, Value: strings.Repeat("a", 64)}, ""), http.StatusUnauthorized},
		{"no cookie and no token", http.MethodGet, nil, http.StatusUnauthorized},
	}
	for _, c := range cases {
		if rec := s.do(c.method, "/tools/thing", "", c.set); rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
	}
	if s.hits[http.MethodDelete] != 0 || s.hits[http.MethodPost] != 2 {
		t.Errorf("protected handler hits: %v, want 2 POST and no DELETE", s.hits)
	}
}

func TestSessionExpires(t *testing.T) {
	s := newLoginStack("tok")
	sess, _ := s.login(t)
	s.clock.t = s.clock.t.Add(sessionTTL - time.Second)
	if rec := s.do(http.MethodGet, "/tools/thing", "", withCookie(sess, "")); rec.Code != http.StatusOK {
		t.Fatalf("before expiry: got %d", rec.Code)
	}
	s.clock.t = s.clock.t.Add(time.Second)
	if rec := s.do(http.MethodGet, "/tools/thing", "", withCookie(sess, "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("at expiry: got %d, want 401", rec.Code)
	}
}

func TestLogoutNeedsCSRFAndEndsTheSession(t *testing.T) {
	s := newLoginStack("tok")
	sess, csrf := s.login(t)
	if rec := s.do(http.MethodPost, "/auth/logout", "", withCookie(sess, "")); rec.Code != http.StatusForbidden {
		t.Fatalf("logout with no CSRF: got %d, want 403", rec.Code)
	}
	rec := s.do(http.MethodPost, "/auth/logout", "", withCookie(sess, csrf.Value))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: got %d", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge >= 0 {
			t.Errorf("logout must clear %s, got max-age %d", c.Name, c.MaxAge)
		}
	}
	if rec := s.do(http.MethodGet, "/tools/thing", "", withCookie(sess, "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: got %d, want 401", rec.Code)
	}
}

func TestSessionStoreIsCapped(t *testing.T) {
	clock := &testClock{t: time.Now()}
	s := NewSessionStore(clock.now)
	s.max = 2
	for i := 0; i < 2; i++ {
		if _, _, _, err := s.Create(); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := s.Create(); err == nil {
		t.Fatal("a full store must refuse a new session")
	}
	clock.t = clock.t.Add(sessionTTL)
	if _, _, _, err := s.Create(); err != nil {
		t.Fatalf("expired sessions must make room: %v", err)
	}
}
