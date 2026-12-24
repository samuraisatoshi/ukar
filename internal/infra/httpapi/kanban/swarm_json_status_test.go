package kbhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type nopProvisioner struct{}

func (nopProvisioner) Provision(context.Context, string, string) (string, error) { return "", nil }
func (nopProvisioner) Release(context.Context, string) error                     { return nil }

// The MCP tool sends workerId; the old callers send worker_id. A worker with
// no session keeps the old answer: only the status field.
func TestSwarmStatus_SingleWorker_BothParamNames_NoSessionKeepsOldShape(t *testing.T) {
	proj := swarmapp.NewSwarmProjection()
	em := swarm.NewInMemoryEmitter()
	defer em.Close()
	svc := swarmapp.NewSwarmService(nopProvisioner{}, tapForTest{inner: em, proj: proj})
	if err := svc.StartWorker(context.Background(), "w1", "feat/a", "run-1"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewSwarmJSONHandlers(svc, proj, "").Register(mux)
	for _, q := range []string{"worker_id=w1", "workerId=w1"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tools/swarm.status?"+q, nil))
		var out map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body.String())
		}
		if len(out) != 1 || out["status"] != string(swarm.StatusActive) {
			t.Fatalf("%s: answer %v, want only {status: active}", q, out)
		}
	}
}

// tapForTest feeds the projection like the composition root tap does.
type tapForTest struct {
	inner *swarm.InMemoryEmitter
	proj  *swarmapp.SwarmProjection
}

func (t tapForTest) Emit(ctx context.Context, ev swarm.SwarmEvent) error {
	if err := t.inner.Emit(ctx, ev); err != nil {
		return err
	}
	_ = t.proj.Apply(ev)
	return nil
}

func (t tapForTest) Subscribe(id swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return t.inner.Subscribe(id)
}

func (t tapForTest) Close() {}
