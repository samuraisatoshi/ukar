package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/opencodeserve"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmopencode"
)

// These tests run the swarm run lifecycle on an isolated, real `opencode serve`
// (v2.3.x) with the real Supervisor, Adapter, tap emitter, finisher and HTTP
// handlers of the composition root. No model call is made: only the server
// process and its lifecycle are under test (CD-SWARM-OPENCODE-V2-API).

type lifecycleRecorder struct{}

func (lifecycleRecorder) Upsert(context.Context, swarmopencode.Record) error { return nil }
func (lifecycleRecorder) Delete(context.Context, string) error               { return nil }

type lifecycleProvisioner struct{}

func (lifecycleProvisioner) Provision(context.Context, string, string) (string, error) {
	return "", nil
}
func (lifecycleProvisioner) Release(context.Context, string) error { return nil }

type lifecycleRig struct {
	t   *testing.T
	mux *http.ServeMux
	sup *opencodeserve.Supervisor
}

func newLifecycleRig(t *testing.T) *lifecycleRig {
	t.Helper()
	if testing.Short() {
		t.Skip("real opencode lifecycle test skipped in -short mode")
	}
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skipf("opencode is not installed (%v): the real-server lifecycle test cannot run", err)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil || !strings.Contains(string(out), "v2.3.") {
		t.Skipf("installed opencode %q (%v); this contract was measured on v2.3.x: lifecycle test skipped", strings.TrimSpace(string(out)), err)
	}
	base := t.TempDir()
	for env, dir := range map[string]string{"XDG_CONFIG_HOME": "cfg", "XDG_DATA_HOME": "data", "XDG_STATE_HOME": "state", "XDG_CACHE_HOME": "cache"} {
		p := filepath.Join(base, dir)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, p)
	}
	proj := filepath.Join(base, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}

	sup := opencodeserve.NewSupervisor(bin, proj)
	adapter := swarmopencode.NewAdapter(sup, lifecycleRecorder{}, "LIFECYCLE-TEST")
	projection := swarmapp.NewSwarmProjection()
	finisher := swarmapp.NewRunFinisher(projection, adapter)
	inner := swarm.NewInMemoryEmitter()
	t.Cleanup(inner.Close)
	tap := &swarmTapEmitter{inner: inner, proj: projection, finisher: finisher}
	svc := swarmapp.NewSwarmService(lifecycleProvisioner{}, tap).WithOpenCodeServerStarter(adapter)
	mux := http.NewServeMux()
	kbhttp.NewSwarmJSONHandlers(svc, projection, "").WithRunFinisher(finisher).Register(mux)
	kbhttp.NewSwarmObservabilityHandlers(sup, projection, adapter).Register(mux)
	// No process of the test may outlive it.
	t.Cleanup(func() {
		for _, r := range sup.ActiveRuns() {
			_ = sup.StopServer(r.RunID)
		}
	})
	return &lifecycleRig{t: t, mux: mux, sup: sup}
}

func (r *lifecycleRig) call(method, path, body string) *httptest.ResponseRecorder {
	r.t.Helper()
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		r.t.Fatalf("%s %s = %d, want 200; body=%s", method, path, rec.Code, rec.Body.String())
	}
	return rec
}

func (r *lifecycleRig) post(path, body string) { r.t.Helper(); r.call(http.MethodPost, path, body) }

// runs returns runId -> port as swarm.run-status reports it.
func (r *lifecycleRig) runs() map[string]int {
	r.t.Helper()
	var out struct {
		Runs []struct {
			RunID string `json:"runId"`
			Port  int    `json:"port"`
		} `json:"runs"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(r.call(http.MethodGet, "/tools/swarm.run-status", "").Body.Bytes(), &out); err != nil {
		r.t.Fatalf("decode run-status: %v", err)
	}
	if out.Count != len(out.Runs) {
		r.t.Fatalf("run-status count %d does not match %d runs", out.Count, len(out.Runs))
	}
	m := make(map[string]int, len(out.Runs))
	for _, run := range out.Runs {
		m[run.RunID] = run.Port
	}
	return m
}

func portListens(port int) bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// waitStopped requires, within 10 s, that run-status no longer lists the run and its port is closed.
func (r *lifecycleRig) waitStopped(runID string, port int) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, listed := r.runs()[runID]
		if !listed && !portListens(port) {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("run %s not stopped within 10 s: listed=%v portListens=%v", runID, listed, portListens(port))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Order 2 of the card: the seal comes before the last worker ends. A second
// worker reuses the server; complete and fail never stop it early.
func TestSwarmLifecycle_RealServer_SealFirst_StopsAfterLastWorker(t *testing.T) {
	r := newLifecycleRig(t)
	r.post("/tools/swarm.start", `{"workerId":"w1","branch":"feat/a","runId":"run-A"}`)
	port := r.runs()["run-A"]
	if port == 0 || !portListens(port) {
		t.Fatalf("after swarm.start the run server must listen: port=%d", port)
	}
	r.post("/tools/swarm.start", `{"workerId":"w2","branch":"feat/b","runId":"run-A"}`)
	if got := r.runs(); len(got) != 1 || got["run-A"] != port {
		t.Fatalf("the second worker must reuse the server on port %d, run-status = %v", port, got)
	}

	r.post("/tools/swarm.run-seal", `{"runId":"run-A"}`)
	r.post("/tools/swarm.complete", `{"workerId":"w1","runId":"run-A"}`)
	if !portListens(port) || r.runs()["run-A"] != port {
		t.Fatal("the server stopped while w2 is still active")
	}

	r.post("/tools/swarm.fail", `{"workerId":"w2","runId":"run-A","reason":"test"}`)
	r.waitStopped("run-A", port)

	var snap map[string]string
	if err := json.Unmarshal(r.call(http.MethodGet, "/tools/swarm.status", "").Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap["w1"] != string(swarm.StatusDone) || snap["w2"] != string(swarm.StatusError) {
		t.Fatalf("swarm.status = %v, want w1 done and w2 error", snap)
	}
	if got := r.sup.ActiveRuns(); len(got) != 0 {
		t.Fatalf("a process is still tracked after the run ended: %v", got)
	}
}

// Order 1 of the card: the last worker ends before the seal. The server stays
// until the seal, and the seal itself stops it.
func TestSwarmLifecycle_RealServer_LastWorkerFirst_SealStopsServer(t *testing.T) {
	r := newLifecycleRig(t)
	r.post("/tools/swarm.start", `{"workerId":"w1","branch":"feat/a","runId":"run-B"}`)
	port := r.runs()["run-B"]
	if port == 0 || !portListens(port) {
		t.Fatalf("after swarm.start the run server must listen: port=%d", port)
	}
	r.post("/tools/swarm.complete", `{"workerId":"w1","runId":"run-B"}`)
	if !portListens(port) || r.runs()["run-B"] != port {
		t.Fatal("the server stopped before the run was sealed")
	}

	r.post("/tools/swarm.run-seal", `{"runId":"run-B"}`)
	r.waitStopped("run-B", port)
	if got := r.sup.ActiveRuns(); len(got) != 0 {
		t.Fatalf("a process is still tracked after the seal: %v", got)
	}
}
