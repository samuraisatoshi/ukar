package oracle

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOracleReindexHandlers_RunStartupPreventsOverlap(t *testing.T) {
	h := NewOracleReindexHandlers(nil)
	mux := http.NewServeMux()
	h.Register(mux)

	release := make(chan struct{})
	started := make(chan struct{})
	if ok := h.RunStartup(func() error {
		close(started)
		<-release
		return nil
	}); !ok {
		t.Fatal("RunStartup returned false on idle handler")
	}
	<-started

	// While boot auto-reindex is in progress, manual POST /tools/oracle.reindex must not overlap.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/oracle.reindex", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "already running" {
		t.Fatalf("body = %v, want status=already running", body)
	}

	// Status reports running=true during startup auto-reindex.
	stRec := httptest.NewRecorder()
	mux.ServeHTTP(stRec, httptest.NewRequest(http.MethodPost, "/tools/oracle.reindex-status", nil))
	var st map[string]any
	_ = json.Unmarshal(stRec.Body.Bytes(), &st)
	if st["running"] != true {
		t.Fatalf("expected running=true during startup reindex, got %v", st)
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		stRec = httptest.NewRecorder()
		mux.ServeHTTP(stRec, httptest.NewRequest(http.MethodPost, "/tools/oracle.reindex-status", nil))
		st = map[string]any{}
		_ = json.Unmarshal(stRec.Body.Bytes(), &st)
		if st["running"] == false && st["last_finished"] != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("startup reindex did not finish cleanly: %v", st)
}
