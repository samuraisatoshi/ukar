package ontology

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/ontology"
)

func TestHandlers_MineAndBriefDegradeGracefullyWhenUnconfigured(t *testing.T) {
	mux := http.NewServeMux()
	NewHandlers(nil).Register(mux)

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/tools/ontology.mine", `{"workspace_id":"ukar"}`},
		{"/tools/ontology.brief", `{"workspace_id":"ukar","target":"auth"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", tc.path, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s invalid json: %v", tc.path, err)
		}
		if out["workspace_id"] != "ukar" {
			t.Fatalf("%s missing workspace_id: %v", tc.path, out)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/tools/ontology.mine", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when workspace_id missing, got %d", rec.Code)
	}

	// Nil miner report shape check.
	var mr app.MineReport
	if mr.InferenceAvailable {
		t.Fatal("default MineReport.InferenceAvailable must be false")
	}

	// Unconfigured edges-verify returns 503 with workspace_id, 400 without.
	evReq := httptest.NewRequest(http.MethodPost, "/tools/ontology.edges-verify", bytes.NewBufferString(`{"workspace_id":"ukar"}`))
	evRec := httptest.NewRecorder()
	mux.ServeHTTP(evRec, evReq)
	if evRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for unconfigured edges-verify, got %d body=%s", evRec.Code, evRec.Body.String())
	}
	evBad := httptest.NewRequest(http.MethodPost, "/tools/ontology.edges-verify", bytes.NewBufferString(`{}`))
	evBadRec := httptest.NewRecorder()
	mux.ServeHTTP(evBadRec, evBad)
	if evBadRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing workspace_id, got %d", evBadRec.Code)
	}
}
