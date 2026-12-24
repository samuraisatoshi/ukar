package kbhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// nopWorkerProvisioner satisfies swarmapp.WorkerProvisioner without touching
// the filesystem — the HTTP layer doesn't care what a real worktree looks
// like, only that Provision/Release succeed.
type nopWorkerProvisioner struct{}

func (nopWorkerProvisioner) Provision(_ context.Context, _, _ string) (string, error) { return "", nil }
func (nopWorkerProvisioner) Release(_ context.Context, _ string) error                { return nil }

// projectingEmitter feeds every successfully-emitted event into proj, exactly
// like cmd/ukar-core's real swarmTapEmitter — but that type is package-private
// to that composition root and thus not importable here, so this test
// rebuilds the minimal projecting behavior it needs (Apply only, no
// run-completion notification: that path is exercised by
// cmd/ukar-core/adapters_test.go).
type projectingEmitter struct {
	inner swarm.SwarmEmitter
	proj  *swarmapp.SwarmProjection
}

func (e *projectingEmitter) Emit(ctx context.Context, event swarm.SwarmEvent) error {
	if err := e.inner.Emit(ctx, event); err != nil {
		return err
	}
	_ = e.proj.Apply(event)
	return nil
}

func (e *projectingEmitter) Subscribe(workerID swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return e.inner.Subscribe(workerID)
}

func (e *projectingEmitter) Close() { e.inner.Close() }

func newTestSwarmJSONHandlers() (*SwarmJSONHandlers, *swarmapp.SwarmProjection) {
	proj := swarmapp.NewSwarmProjection()
	emitter := &projectingEmitter{inner: swarm.NewInMemoryEmitter(), proj: proj}
	svc := swarmapp.NewSwarmService(nopWorkerProvisioner{}, emitter)
	return NewSwarmJSONHandlers(svc, proj, ""), proj
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestSwarmJSONHandlers_Start_MissingRunID_BadRequest(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSwarmJSONHandlers_Complete_MissingRunID_BadRequest(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.complete", `{"workerId":"w1"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSwarmJSONHandlers_Fail_MissingRunID_BadRequest(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.fail", `{"workerId":"w1"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSwarmJSONHandlers_Start_WithRunID_Succeeds(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x","runId":"run-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSwarmJSONHandlers_RunSeal_MissingRunID_BadRequest(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.run-seal", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSwarmJSONHandlers_RunSeal_Idempotent(t *testing.T) {
	h, _ := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	for i := 0; i < 2; i++ {
		rec := doJSON(t, mux, http.MethodPost, "/tools/swarm.run-seal", `{"runId":"run-1"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d: status = %d, want 200; body=%s", i, rec.Code, rec.Body.String())
		}
	}
}

// End-to-end through the HTTP layer: start two workers under one run, seal,
// complete both — the run only becomes complete after sealing AND both
// workers finishing, in that combined order (CD-SWARM-RUN-AGGREGATE).
func TestSwarmJSONHandlers_FullRunLifecycle_CompletesOnlyAfterSealAndAllWorkersDone(t *testing.T) {
	h, proj := newTestSwarmJSONHandlers()
	mux := http.NewServeMux()
	h.Register(mux)

	must200 := func(method, path, body string) {
		t.Helper()
		rec := doJSON(t, mux, method, path, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: status = %d, want 200; body=%s", method, path, rec.Code, rec.Body.String())
		}
	}

	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.complete", `{"workerId":"w1","runId":"run-1"}`)
	if proj.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want false — run-1 not sealed and w2 hasn't even started")
	}

	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w2","branch":"feat/y","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.run-seal", `{"runId":"run-1"}`)
	if proj.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want false — w2 is still active even though sealed")
	}

	must200(http.MethodPost, "/tools/swarm.complete", `{"workerId":"w2","runId":"run-1"}`)
	if !proj.IsRunComplete("run-1") {
		t.Fatal("IsRunComplete: want true — sealed and both workers terminal")
	}

	var snap map[string]string
	statusRec := doJSON(t, mux, http.MethodGet, "/tools/swarm.status", "")
	if err := json.Unmarshal(statusRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if snap["w1"] != string(swarm.StatusDone) || snap["w2"] != string(swarm.StatusDone) {
		t.Fatalf("snapshot = %v, want both w1 and w2 done", snap)
	}
}

// finishingEmitter is projectingEmitter plus the run finisher, like cmd/ukar-core's tap.
type finishingEmitter struct {
	projectingEmitter
	finisher *swarmapp.RunFinisher
}

func (e *finishingEmitter) Emit(ctx context.Context, event swarm.SwarmEvent) error {
	if err := e.projectingEmitter.Emit(ctx, event); err != nil {
		return err
	}
	_, _ = e.finisher.Check(ctx, event.RunID)
	return nil
}

// newFinishingMux wires handlers, tap and finisher the way cmd/ukar-core does.
func newFinishingMux(t *testing.T) (*http.ServeMux, *fakeRunCompletionNotifier, func(method, path, body string)) {
	t.Helper()
	proj := swarmapp.NewSwarmProjection()
	notifier := &fakeRunCompletionNotifier{}
	finisher := swarmapp.NewRunFinisher(proj, notifier)
	emitter := &finishingEmitter{projectingEmitter: projectingEmitter{inner: swarm.NewInMemoryEmitter(), proj: proj}, finisher: finisher}
	h := NewSwarmJSONHandlers(swarmapp.NewSwarmService(nopWorkerProvisioner{}, emitter), proj, "").WithRunFinisher(finisher)
	mux := http.NewServeMux()
	h.Register(mux)
	must200 := func(method, path, body string) {
		t.Helper()
		if rec := doJSON(t, mux, method, path, body); rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d, want 200; body=%s", method, path, rec.Code, rec.Body.String())
		}
	}
	return mux, notifier, must200
}

// Order 1: the last worker ends before the seal. swarm.run-seal must stop the run.
func TestSwarmJSONHandlers_RunSeal_AfterLastWorkerEnded_FinishesRun(t *testing.T) {
	_, notifier, must200 := newFinishingMux(t)
	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.complete", `{"workerId":"w1","runId":"run-1"}`)
	if len(notifier.notified) != 0 {
		t.Fatalf("run finished before the seal: %v", notifier.notified)
	}
	must200(http.MethodPost, "/tools/swarm.run-seal", `{"runId":"run-1"}`)
	if len(notifier.notified) != 1 || notifier.notified[0] != "run-1" {
		t.Fatalf("notified = %v, want exactly [run-1] after the seal", notifier.notified)
	}
}

// Order 2: the seal comes first. complete and fail never finish the run while a sibling is active.
func TestSwarmJSONHandlers_Complete_Fail_FinishRunOnlyAfterSealAndLastWorker(t *testing.T) {
	_, notifier, must200 := newFinishingMux(t)
	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w2","branch":"feat/y","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.run-seal", `{"runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.complete", `{"workerId":"w1","runId":"run-1"}`)
	if len(notifier.notified) != 0 {
		t.Fatalf("run finished while w2 is active: %v", notifier.notified)
	}
	must200(http.MethodPost, "/tools/swarm.fail", `{"workerId":"w2","runId":"run-1","reason":"x"}`)
	if len(notifier.notified) != 1 || notifier.notified[0] != "run-1" {
		t.Fatalf("notified = %v, want exactly [run-1] after the last worker ended", notifier.notified)
	}
}

func TestSwarmJSONHandlers_Complete_OnUnsealedRun_NeverFinishesIt(t *testing.T) {
	_, notifier, must200 := newFinishingMux(t)
	must200(http.MethodPost, "/tools/swarm.start", `{"workerId":"w1","branch":"feat/x","runId":"run-1"}`)
	must200(http.MethodPost, "/tools/swarm.complete", `{"workerId":"w1","runId":"run-1"}`)
	if len(notifier.notified) != 0 {
		t.Fatalf("an unsealed run must not finish: %v", notifier.notified)
	}
}
