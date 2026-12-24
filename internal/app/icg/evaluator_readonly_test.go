package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// TestCollectAllEnvsWritesNothing: the read-only path gives the same verdicts as EvaluateEnv and saves
// no run, no entity compliance and no gate.
func TestCollectAllEnvsWritesNothing(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("svc-1", "service", "prod", "api", nil))
	store.addEntity(entity("svc-2", "service", "dev", "api", map[string]any{"service_account": "sa@x"}))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sa-required", icg.DomainIAM, icg.SeverityViolation, map[string]any{
			"for_type": "service", "condition": "metadata.service_account != null", "message": "sa required",
		}),
	}}
	ev := icgapp.NewICGEvaluator(store, ps)
	got, n, err := ev.CollectAllEnvs(context.Background(), testWorkspaceID)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if n != 2 || len(store.complianceDB) != 0 || store.gate.Status != "" {
		t.Fatalf("read only must write nothing: entities %d runs %d gate %+v", n, len(store.complianceDB), store.gate)
	}
	for _, e := range store.entities {
		if e.ComplianceStatus != icg.StatusUnknown {
			t.Errorf("entity %s compliance changed to %s", e.ID, e.ComplianceStatus)
		}
	}
	var envs []string
	verdict := map[string]bool{}
	for _, r := range got {
		if r.PolicyID == "sa-required" {
			envs = append(envs, r.Env)
			verdict[r.EntityID] = r.Pass
		}
	}
	if len(envs) != 2 || envs[0] != "dev" || envs[1] != "prod" || verdict["svc-1"] || !verdict["svc-2"] {
		t.Errorf("envs %v verdicts %v", envs, verdict)
	}
	ids, err := ev.ActivePolicyIDs(context.Background())
	if err != nil || !ids["sa-required"] {
		t.Errorf("active ids %v %v", ids, err)
	}
}
