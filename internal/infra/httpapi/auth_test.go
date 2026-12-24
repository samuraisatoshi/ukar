package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
}

func TestRequireToken_NoTokenIsNoOp(t *testing.T) {
	h := RequireToken("")(okHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("empty token must be a no-op (dev mode); got %d", rec.Code)
	}
}

func TestRequireToken_RejectsMissingAndBadToken(t *testing.T) {
	h := RequireToken("s3cret")(okHandler())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/x", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("missing token: want 401, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/x", nil)
	r.Header.Set("Authorization", "Bearer wrong")
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("bad token: want 401, got %d", rec.Code)
	}
}

func TestRequireToken_AllowsValidToken(t *testing.T) {
	h := RequireToken("s3cret")(okHandler())
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/x", nil)
	r.Header.Set("Authorization", "Bearer s3cret")
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Errorf("valid token: want 200, got %d", rec.Code)
	}
}

func TestRequireToken_HealthAlwaysOpen(t *testing.T) {
	h := RequireToken("s3cret")(okHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/health must be open even with auth on; got %d", rec.Code)
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8080": true,
		"localhost:8080": true,
		"[::1]:8080":     true,
		":8080":          false, // all interfaces
		"0.0.0.0:8080":   false,
		"192.168.1.10:8080": false,
	}
	for addr, want := range cases {
		if got := IsLoopbackAddr(addr); got != want {
			t.Errorf("IsLoopbackAddr(%q): want %v, got %v", addr, want, got)
		}
	}
}

func TestDecodeJSON_RejectsOversizeBody(t *testing.T) {
	rec := httptest.NewRecorder()
	// A large but well-formed JSON string value so the decoder keeps reading
	// past the cap (an invalid blob would fail as a syntax error first).
	body := `{"a":"` + strings.Repeat("x", MaxRequestBodyBytes+16) + `"}`
	r := httptest.NewRequest(http.MethodPost, "/tools/x", strings.NewReader(body))
	var dst map[string]any
	if decodeJSON(rec, r, &dst) {
		t.Fatal("oversize body must be rejected")
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("want 413, got %d", rec.Code)
	}
}

func TestDecodeJSON_AcceptsSmallBody(t *testing.T) {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/tools/x", strings.NewReader(`{"a":1}`))
	var dst map[string]any
	if !decodeJSON(rec, r, &dst) {
		t.Fatalf("small valid body must decode; got %d", rec.Code)
	}
}
