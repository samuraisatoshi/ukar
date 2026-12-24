package raghttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

type fakeDeltaStatusPort struct {
	st dmapp.DeltaQueueStatus
}

func (f fakeDeltaStatusPort) Status(ws string) dmapp.DeltaQueueStatus {
	st := f.st
	st.WorkspaceID = ws
	return st
}

type deltaStubRAGIndexJobs struct{}

func (deltaStubRAGIndexJobs) Start(context.Context, string, bool) (dmapp.RAGIndexJobView, bool, error) {
	return dmapp.RAGIndexJobView{}, false, nil
}
func (deltaStubRAGIndexJobs) Status(_, _ string) (dmapp.RAGIndexJobView, bool) {
	return dmapp.RAGIndexJobView{}, false
}

func TestDomainMapDeltaStatus_Endpoint(t *testing.T) {
	mux := http.NewServeMux()
	h := NewDomainMapRAGIndexHandlers(deltaStubRAGIndexJobs{}).WithDeltaStatus(fakeDeltaStatusPort{
		st: dmapp.DeltaQueueStatus{PendingFiles: 2, PendingOntology: 1, LagMillis: 150, LatestEpoch: 5, IndexedEpoch: 3},
	})
	h.Register(mux)

	// Missing workspace_id -> 400.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.delta-status", bytes.NewBufferString(`{}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// Valid workspace_id -> 200 with queue lag.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/tools/domainmap.delta-status", bytes.NewBufferString(`{"workspace_id":"ws-1"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got dmapp.DeltaQueueStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.WorkspaceID != "ws-1" || got.PendingFiles != 2 || got.PendingOntology != 1 || got.LagMillis != 150 {
		t.Fatalf("unexpected delta status: %+v", got)
	}
}
