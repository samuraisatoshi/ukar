package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRequireToken_HealthExactOnly verifies that /health is open by exact match
// but /healthz and /health-internal require a Bearer token (Fix 4 — CD-703).
func TestRequireToken_HealthExactOnly(t *testing.T) {
	h := RequireToken("tok")(okHandler())

	// /health exact → allowed without token
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/health exact: want 200, got %d", rec.Code)
	}

	// /healthz → NOT in unauthenticatedExact, NOT in prefixes → must require token
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("/healthz must require token; got %d", rec.Code)
	}

	// /health-internal → same; must require token
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health-internal", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("/health-internal must require token; got %d", rec.Code)
	}

	// /healthz with valid token → allowed
	rec = httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r.Header.Set("Authorization", "Bearer tok")
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Errorf("/healthz with valid token: want 200, got %d", rec.Code)
	}
}

// TestRequireToken_WebAndUIPrefixes verifies that /web/* and /ui/* still bypass
// auth via prefix match.
// Only static files skip the token: /web/ and /ui/assets/. Each other /ui/ path needs it (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
func TestRequireToken_WebAndUIPrefixes(t *testing.T) {
	h := RequireToken("tok")(okHandler())
	cases := map[string]int{
		"/web/": http.StatusOK, "/web/index.html": http.StatusOK, "/ui/assets/app.css": http.StatusOK,
		"/ui/": http.StatusUnauthorized, "/ui/app": http.StatusUnauthorized, "/ui/dashboard": http.StatusUnauthorized,
		"/ui/api/pty/sessions": http.StatusUnauthorized, "/ui/api/credentials/store": http.StatusUnauthorized,
		"/ui/domainmap-graph": http.StatusUnauthorized, "/ui/assets": http.StatusUnauthorized,
	}
	for path, want := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%q off loopback with no token: got %d, want %d", path, rec.Code, want)
		}
	}
}
