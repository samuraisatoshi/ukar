package kbhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type fakeWSResolver struct {
	byWS map[string]swarmapp.WorkerProvisioner
}

func (f *fakeWSResolver) Resolve(_ context.Context, wsID string) (swarmapp.WorkerProvisioner, string, error) {
	if p, ok := f.byWS[wsID]; ok {
		return p, "/repo/" + wsID, nil
	}
	return nil, "", errors.New("workspace not found: " + wsID)
}

type namedProv struct{ prefix string }

func (p namedProv) Provision(_ context.Context, workerID, _ string) (string, error) {
	return p.prefix + "/" + workerID, nil
}
func (p namedProv) Release(context.Context, string) error { return nil }

func TestSwarmStart_DefaultsToNativeAndReturnsWorktreeBrief(t *testing.T) {
	proj := swarmapp.NewSwarmProjection()
	em := swarm.NewInMemoryEmitter()
	t.Cleanup(em.Close)
	resolver := &fakeWSResolver{byWS: map[string]swarmapp.WorkerProvisioner{
		"ws-alpha": namedProv{prefix: "/wt-alpha"},
	}}
	svc := swarmapp.NewSwarmService(namedProv{prefix: "/wt-boot"}, tapForTest{inner: em, proj: proj}).
		WithWorkspaceResolver(resolver)
	mux := http.NewServeMux()
	NewSwarmJSONHandlers(svc, proj, "").Register(mux)

	rec := postStart(mux, `{"workerId":"w-nat","branch":"feat/nat","runId":"r-nat","workspace_id":"ws-alpha","cardTaskId":"CT-1","agentId":"arch"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["runtime"] != "native" {
		t.Fatalf("runtime=%v, want native", out["runtime"])
	}
	if out["worktreePath"] != "/wt-alpha/w-nat" {
		t.Fatalf("worktreePath=%v, want /wt-alpha/w-nat", out["worktreePath"])
	}
	if out["workspaceId"] != "ws-alpha" {
		t.Fatalf("workspaceId=%v, want ws-alpha", out["workspaceId"])
	}
	brief, _ := out["workerBrief"].(string)
	if !strings.Contains(brief, "/wt-alpha/w-nat") || !strings.Contains(brief, "swarm.complete") {
		t.Fatalf("unexpected workerBrief: %q", brief)
	}

	// Unknown workspace must fail closed instead of falling back to /wt-boot.
	bad := postStart(mux, `{"workerId":"w-bad","branch":"feat/bad","runId":"r-bad","workspace_id":"ws-unknown"}`)
	if bad.Code == http.StatusOK {
		t.Fatalf("expected failure for unknown workspace, got 200 %s", bad.Body.String())
	}
}
