package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Console login session (CD-SEC-CONSOLE-LOGIN-SESSION). Scope doc: obsidian-vault/12-Scope-Docs/CD-SEC-CONSOLE-LOGIN-SESSION.md.
const (
	// SessionCookie holds the session id. The __Host- prefix makes the browser require Secure, Path=/ and no Domain.
	SessionCookie = "__Host-ukar_session"
	// CSRFCookie holds the CSRF value of the session. The SPA reads it and sends it back in CSRFHeader.
	CSRFCookie = "__Host-ukar_csrf"
	// CSRFHeader must carry the CSRF value on an unsafe method that the session cookie authenticates.
	CSRFHeader = "X-Ukar-CSRF"

	sessionTTL      = 12 * time.Hour
	maxSessions     = 1000
	maxLoginBodyLen = 4 << 10
)

// ErrSessionStoreFull tells that the store holds maxSessions live sessions.
var ErrSessionStoreFull = errors.New("httpapi: session store is full")

type session struct {
	csrf    string
	expires time.Time
}

// SessionStore keeps console sessions in memory, with an absolute TTL and a size cap. A restart logs everyone out.
type SessionStore struct {
	mu  sync.Mutex
	now func() time.Time
	ttl time.Duration
	max int
	m   map[string]session
}

// NewSessionStore gives an empty store. now is the clock, injectable for tests.
func NewSessionStore(now func() time.Time) *SessionStore {
	return &SessionStore{now: now, ttl: sessionTTL, max: maxSessions, m: map[string]session{}}
}

// Create starts a session. It gives the id, the CSRF value and the expiry.
func (s *SessionStore) Create() (id, csrf string, expires time.Time, err error) {
	if id, err = randomHex(32); err != nil {
		return "", "", time.Time{}, err
	}
	if csrf, err = randomHex(32); err != nil {
		return "", "", time.Time{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, v := range s.m {
		if !now.Before(v.expires) {
			delete(s.m, k)
		}
	}
	if len(s.m) >= s.max {
		return "", "", time.Time{}, fmt.Errorf("%w: %d live sessions", ErrSessionStoreFull, len(s.m))
	}
	expires = now.Add(s.ttl)
	s.m[id] = session{csrf: csrf, expires: expires}
	return id, csrf, expires, nil
}

// Lookup gives the CSRF value of a live session. An unknown or expired id gives ok=false.
func (s *SessionStore) Lookup(id string) (csrf string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, found := s.m[id]
	if !found {
		return "", false
	}
	if !s.now().Before(v.expires) {
		delete(s.m, id)
		return "", false
	}
	return v.csrf, true
}

// Delete ends a session. An unknown id is not an error.
func (s *SessionStore) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("httpapi: read %d random bytes: %w", n, err)
	}
	return hex.EncodeToString(b), nil
}

// Option changes RequireToken.
type Option func(*authConfig)

type authConfig struct {
	sessions         *SessionStore
	noLoopbackBypass bool
	apiKeys          APIKeyValidator
}

// WithSessions lets RequireToken accept a session cookie from the console login.
func WithSessions(s *SessionStore) Option {
	return func(c *authConfig) { c.sessions = s }
}

// isUnsafeMethod tells if a method can change state, so a cookie-authenticated request needs the CSRF header.
func isUnsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// checkSession authenticates r by its session cookie. It gives the HTTP status of the refusal, or 0 to let it in.
func checkSession(s *SessionStore, r *http.Request) int {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return http.StatusUnauthorized
	}
	csrf, ok := s.Lookup(c.Value)
	if !ok {
		return http.StatusUnauthorized
	}
	if isUnsafeMethod(r.Method) && subtle.ConstantTimeCompare([]byte(r.Header.Get(CSRFHeader)), []byte(csrf)) != 1 {
		return http.StatusForbidden
	}
	return 0
}

func sessionCookies(id, csrf string, maxAge int) []*http.Cookie {
	return []*http.Cookie{
		{Name: SessionCookie, Value: id, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode},
		// #nosec G124 -- Double-submit CSRF cookie must remain readable by SPA JavaScript.
		{Name: CSRFCookie, Value: csrf, Path: "/", MaxAge: maxAge, Secure: true, SameSite: http.SameSiteStrictMode},
	}
}

// LoginHandler serves POST /auth/login with the body {"token": "..."}. A right token starts a session and sets the
// cookies. It refuses when no API token is set, because two empty values would compare equal.
func LoginHandler(token string, s *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			writeError(w, http.StatusForbidden, "console login is off: ukar-core has no API token")
			return
		}
		var body struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBodyLen)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "login body must be JSON {\"token\": \"...\"}: "+err.Error())
			return
		}
		if subtle.ConstantTimeCompare([]byte(body.Token), []byte(token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		id, csrf, _, err := s.Create()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "cannot start a console session: "+err.Error())
			return
		}
		for _, c := range sessionCookies(id, csrf, int(sessionTTL/time.Second)) {
			http.SetCookie(w, c)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// LogoutHandler serves POST /auth/logout behind RequireToken, so it needs the session and the CSRF header.
// It ends the session of the cookie and clears both cookies.
func LogoutHandler(s *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(SessionCookie); err == nil {
			s.Delete(c.Value)
		}
		for _, c := range sessionCookies("", "", -1) {
			http.SetCookie(w, c)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
