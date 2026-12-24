package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// TestNewServer_WireHeaderOnEveryResponse covers a 200, a 404 and a 401 from the token guard.
func TestNewServer_WireHeaderOnEveryResponse(t *testing.T) {
	cases := []struct {
		name, token, path string
		code              int
	}{
		{"health", "", "/health", http.StatusOK},
		{"unknown route", "", "/no-such-route", http.StatusNotFound},
		{"missing token", "secret-token", "/tools/ref.read", http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := NewServer("127.0.0.1:0", "test", tc.token, nil, nil)
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.code || rec.Header().Get(httpapi.WireHeader) != httpapi.WireVersion {
				t.Fatalf("code %d header %q, want %d %q", rec.Code, rec.Header().Get(httpapi.WireHeader), tc.code, httpapi.WireVersion)
			}
		})
	}
}
