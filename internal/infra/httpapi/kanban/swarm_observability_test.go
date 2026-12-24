package kbhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/opencodeserve"
)

type fakeActiveRunLister struct {
	runs []opencodeserve.ActiveRun
}

func (f *fakeActiveRunLister) ActiveRuns() []opencodeserve.ActiveRun { return f.runs }

type fakeRunCompletionNotifier struct {
	notified []string
	err      error
}

func (f *fakeRunCompletionNotifier) NotifyRunCompleted(_ context.Context, runID string) error {
	if f.err != nil {
		return f.err
	}
	f.notified = append(f.notified, runID)
	return nil
}

func withAgentToken(t *testing.T, value string) {
	t.Helper()
	prev, had := os.LookupEnv("UKAR_AGENT_TOKEN")
	if value == "" {
		_ = os.Unsetenv("UKAR_AGENT_TOKEN")
	} else {
		_ = os.Setenv("UKAR_AGENT_TOKEN", value)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("UKAR_AGENT_TOKEN", prev)
		} else {
			_ = os.Unsetenv("UKAR_AGENT_TOKEN")
		}
	})
}

func TestSwarmObservability_RunStatus_UnionsActiveRunsAndProjection(t *testing.T) {
	withAgentToken(t, "")
	runs := &fakeActiveRunLister{runs: []opencodeserve.ActiveRun{
		{RunID: "run-1", Port: 4096, PID: 111}, // server up, no worker event landed yet
	}}
	proj := swarmapp.NewSwarmProjection()
	w1, _ := swarm.NewWorkerID("w1")
	if err := proj.Apply(swarm.SwarmEvent{WorkerID: w1, RunID: "run-2", Kind: swarm.EventWorkerStarted}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	proj.MarkRunSealed("run-2")

	h := NewSwarmObservabilityHandlers(runs, proj, &fakeRunCompletionNotifier{})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodGet, "/tools/swarm.run-status", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Runs []struct {
			RunID   string `json:"runId"`
			Port    int    `json:"port"`
			Workers int    `json:"workers"`
			Sealed  bool   `json:"sealed"`
		} `json:"runs"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Count != 2 {
		t.Fatalf("count = %d, want 2 (run-1 from ActiveRuns, run-2 from projection): %+v", body.Count, body.Runs)
	}
	byID := map[string]int{}
	for i, r := range body.Runs {
		byID[r.RunID] = i
	}
	if run1 := body.Runs[byID["run-1"]]; run1.Port != 4096 || run1.Workers != 0 {
		t.Errorf("run-1 = %+v, want Port=4096 Workers=0 (no projection entry)", run1)
	}
	if run2 := body.Runs[byID["run-2"]]; run2.Port != 0 || run2.Workers != 1 || !run2.Sealed {
		t.Errorf("run-2 = %+v, want Port=0 Workers=1 Sealed=true (no ActiveRuns entry)", run2)
	}
}

func TestSwarmObservability_RunTeardown_NoTokenConfigured_ServiceUnavailable(t *testing.T) {
	withAgentToken(t, "")
	h := NewSwarmObservabilityHandlers(&fakeActiveRunLister{}, swarmapp.NewSwarmProjection(), &fakeRunCompletionNotifier{})
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"runId":"run-1","registrationToken":"whatever"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.run-teardown", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
}

func TestSwarmObservability_RunTeardown_WrongToken_Unauthorized(t *testing.T) {
	withAgentToken(t, "correct-token")
	h := NewSwarmObservabilityHandlers(&fakeActiveRunLister{}, swarmapp.NewSwarmProjection(), &fakeRunCompletionNotifier{})
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"runId":"run-1","registrationToken":"wrong"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.run-teardown", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestSwarmObservability_RunTeardown_RejectsEmptyRunID(t *testing.T) {
	withAgentToken(t, "correct-token")
	h := NewSwarmObservabilityHandlers(&fakeActiveRunLister{}, swarmapp.NewSwarmProjection(), &fakeRunCompletionNotifier{})
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"runId":"","registrationToken":"correct-token"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.run-teardown", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestSwarmObservability_RunTeardown_CorrectToken_NotifiesAndTombstonesRun(t *testing.T) {
	withAgentToken(t, "correct-token")
	notifier := &fakeRunCompletionNotifier{}
	proj := swarmapp.NewSwarmProjection()
	w1, _ := swarm.NewWorkerID("w1")
	if err := proj.Apply(swarm.SwarmEvent{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerStarted}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	proj.MarkRunSealed("run-1")

	h := NewSwarmObservabilityHandlers(&fakeActiveRunLister{}, proj, notifier)
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"runId":"run-1","registrationToken":"correct-token"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.run-teardown", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if len(notifier.notified) != 1 || notifier.notified[0] != "run-1" {
		t.Errorf("NotifyRunCompleted calls = %v, want exactly [run-1]", notifier.notified)
	}
	// MarkRunTornDown (NOT ForgetRun) must have run: run-1 stays visible in
	// RunSummaries — tombstoned as sealed, not erased — even though its
	// worker never actually went terminal. Erasing membership here would let
	// a later real completion event for that worker resurrect the run.
	found := false
	for _, s := range proj.RunSummaries() {
		if s.RunID == "run-1" {
			found = true
			if !s.Sealed {
				t.Errorf("run-1 summary after teardown = %+v, want Sealed=true (tombstoned)", s)
			}
		}
	}
	if !found {
		t.Error("run-1 must still be present in RunSummaries after teardown (tombstoned, not erased)")
	}
	// The tombstone must be permanent: TryMarkRunCompleted can never fire
	// again for this runID, even if IsRunComplete would otherwise hold.
	if proj.TryMarkRunCompleted("run-1") {
		t.Error("TryMarkRunCompleted: want false forever after teardown — notified is already latched")
	}
}

func TestSwarmObservability_RunTeardown_NotifierFailure_PropagatesAndSkipsTombstone(t *testing.T) {
	withAgentToken(t, "correct-token")
	notifier := &fakeRunCompletionNotifier{err: context.DeadlineExceeded}
	proj := swarmapp.NewSwarmProjection()
	w1, _ := swarm.NewWorkerID("w1")
	if err := proj.Apply(swarm.SwarmEvent{WorkerID: w1, RunID: "run-1", Kind: swarm.EventWorkerStarted}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	proj.MarkRunSealed("run-1")

	h := NewSwarmObservabilityHandlers(&fakeActiveRunLister{}, proj, notifier)
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"runId":"run-1","registrationToken":"correct-token"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.run-teardown", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	found := false
	for _, s := range proj.RunSummaries() {
		if s.RunID == "run-1" {
			found = true
		}
	}
	if !found {
		t.Error("run-1 must still be present in RunSummaries — ForgetRun must not run when the notifier itself failed")
	}
}
