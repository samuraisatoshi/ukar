package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/opencodeserve"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmopencode"
)

// dirProvisioner gives every worker the same real directory.
type dirProvisioner struct{ dir string }

func (p dirProvisioner) Provision(context.Context, string, string) (string, error) { return p.dir, nil }
func (dirProvisioner) Release(context.Context, string) error                       { return nil }

// isolatedOpencode skips unless opencode v2.3.x is installed, and points every
// XDG directory to a temp dir. It returns the binary and a project directory.
func isolatedOpencode(t *testing.T) (string, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("real opencode test skipped in -short mode")
	}
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skipf("opencode is not installed (%v): the real worker-session test cannot run", err)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil || !strings.Contains(string(out), "v2.3.") {
		t.Skipf("installed opencode %q (%v); the contract was measured on v2.3.x: test skipped", strings.TrimSpace(string(out)), err)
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
	return bin, proj
}

// AC3 of CD-SWARM-WORKER-SESSION-WIRING. The provider ukar-no-route is in no
// catalog, so the run fails with provider.no-route and no model is called.
func TestSwarmWorkerSession_RealServer_NoRoute_OneFailedEvent_ThenSealStops(t *testing.T) {
	bin, proj := isolatedOpencode(t)
	sup := opencodeserve.NewSupervisor(bin, proj)
	t.Cleanup(func() {
		for _, r := range sup.ActiveRuns() {
			_ = sup.StopServer(r.RunID)
		}
	})
	adapter := swarmopencode.NewAdapter(sup, lifecycleRecorder{}, "WORKER-SESSION-TEST")
	projection := swarmapp.NewSwarmProjection()
	reg := swarmapp.NewWorkerRegistry(adapter)
	finisher := swarmapp.NewRunFinisher(projection, reg)
	inner := swarm.NewInMemoryEmitter()
	t.Cleanup(inner.Close)
	tap := &swarmTapEmitter{inner: inner, proj: projection, finisher: finisher}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// As in production, the worktree is not the server directory.
	svc := swarmapp.NewSwarmService(dirProvisioner{dir: t.TempDir()}, tap).
		WithOpenCodeServerStarter(adapter).
		WithWorkerSessions(ctx, opencodeserve.NewWorkerSessions(sup, 50*time.Millisecond), reg, 60*time.Second)
	mux := http.NewServeMux()
	kbhttp.NewSwarmJSONHandlers(svc, projection, "").WithRunFinisher(finisher).Register(mux)
	kbhttp.NewSwarmObservabilityHandlers(sup, projection, adapter).Register(mux)
	rig := &lifecycleRig{t: t, mux: mux, sup: sup}

	wid, _ := swarm.NewWorkerID("w1")
	events, unsubscribe := inner.Subscribe(wid)
	defer unsubscribe()
	startCtx, startCancel := context.WithTimeout(ctx, 60*time.Second)
	defer startCancel()
	opts := swarmapp.StartOptions{Prompt: "ping", ProviderID: "ukar-no-route", ModelID: "none"}
	if err := svc.StartWorkerWith(startCtx, "w1", "feat/a", "run-S", opts); err != nil {
		t.Fatalf("StartWorkerWith: %v", err)
	}
	port := rig.runs()["run-S"]
	if port == 0 || !portListens(port) {
		t.Fatalf("the run server must listen after the start: port=%d", port)
	}
	var st map[string]string
	if err := json.Unmarshal(rig.call(http.MethodGet, "/tools/swarm.status?workerId=w1", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	sessionID := st["sessionId"]
	if !strings.HasPrefix(sessionID, "ses") {
		t.Fatalf("swarm.status = %v, want a sessionId", st)
	}

	terminals := collectTerminals(t, events, 30*time.Second)
	if len(terminals) != 1 || terminals[0].Kind != swarm.EventWorkerFailed || !strings.Contains(terminals[0].Err, "provider.no-route") {
		t.Fatalf("terminal events = %+v, want exactly one worker-failed with provider.no-route", terminals)
	}
	t.Logf("worker failed once: %s", terminals[0].Err)
	c, err := sup.Client("run-S")
	if err != nil {
		t.Fatalf("the server must still run before the seal: %v", err)
	}
	_, err = c.Session(ctx, sessionID)
	var apiErr *opencodeserve.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("session %s after the end = %v, want 404 (deleted)", sessionID, err)
	}

	rig.post("/tools/swarm.run-seal", `{"runId":"run-S"}`)
	rig.waitStopped("run-S", port)
	if got := sup.ActiveRuns(); len(got) != 0 {
		t.Fatalf("a server is still tracked after the seal: %v", got)
	}
}

// collectTerminals reads events until the first terminal one, then 500 ms
// more, so a duplicate terminal event would be seen.
func collectTerminals(t *testing.T, ch <-chan swarm.SwarmEvent, limit time.Duration) []swarm.SwarmEvent {
	t.Helper()
	var out []swarm.SwarmEvent
	deadline := time.After(limit)
	var grace <-chan time.Time
	for {
		select {
		case ev := <-ch:
			if ev.Kind == swarm.EventWorkerCompleted || ev.Kind == swarm.EventWorkerFailed {
				out = append(out, ev)
				if grace == nil {
					grace = time.After(500 * time.Millisecond)
				}
			}
		case <-grace:
			return out
		case <-deadline:
			t.Fatalf("no terminal event within %s", limit)
			return nil
		}
	}
}
