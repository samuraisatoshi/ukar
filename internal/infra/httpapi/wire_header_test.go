package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func wireTestMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, map[string]int{"n": 1}) })
	mux.HandleFunc("GET /boom", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusInternalServerError, errors.New("db down").Error())
	})
	mux.HandleFunc("GET /web/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><title>Ukar</title><main>console</main>"))
	})
	return mux
}

func TestWithWireHeader_EveryStatusAndUnchangedBodies(t *testing.T) {
	plain := wireTestMux()
	wrapped := WithWireHeader(wireTestMux())
	cases := []struct {
		path string
		code int
	}{
		{"/ok", http.StatusOK},
		{"/missing", http.StatusNotFound},
		{"/boom", http.StatusInternalServerError},
		{"/web/index.html", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			want, got := httptest.NewRecorder(), httptest.NewRecorder()
			plain.ServeHTTP(want, httptest.NewRequest(http.MethodGet, tc.path, nil))
			wrapped.ServeHTTP(got, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if got.Code != tc.code || got.Header().Get(WireHeader) != WireVersion {
				t.Fatalf("code %d header %q, want %d %q", got.Code, got.Header().Get(WireHeader), tc.code, WireVersion)
			}
			if got.Body.String() != want.Body.String() || got.Header().Get("Content-Type") != want.Header().Get("Content-Type") {
				t.Fatalf("body or content type changed: %q vs %q", got.Body, want.Body)
			}
		})
	}
}
