package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func errBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, rec.Body.String())
	}
	return m["error"]
}

// CD-086: 5xx responses must not leak internal detail (paths, SQL, driver text).
func TestWriteError_SanitisesServerErrors(t *testing.T) {
	rec := httptest.NewRecorder()
	leak := "open /srv/secret/config.yaml: permission denied; pq: SELECT * FROM kb_cards"
	writeError(rec, http.StatusInternalServerError, leak)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: want 500, got %d", rec.Code)
	}
	got := errBody(t, rec)
	if got != "internal error" {
		t.Errorf("500 body must be generic, got %q", got)
	}
	if strings.Contains(rec.Body.String(), "/srv/secret") || strings.Contains(rec.Body.String(), "kb_cards") {
		t.Errorf("500 body leaked internal detail: %s", rec.Body.String())
	}
}

// 4xx sentinels stay informative so clients keep actionable validation feedback.
func TestWriteError_KeepsClientErrorMessages(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity} {
		rec := httptest.NewRecorder()
		writeError(rec, status, "card not found")
		if got := errBody(t, rec); got != "card not found" {
			t.Errorf("status %d: want informative message, got %q", status, got)
		}
	}
}
