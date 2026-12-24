package icgapp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// TestForClassReachesEachSubclass runs a for_class rule through the evaluator.
// It reaches each datastore subtype, and no entity of another class.
func TestForClassReachesEachSubclass(t *testing.T) {
	store := newFakeStore()
	for _, e := range []icg.Entity{
		{ID: "dev:cloud_sql_instance:db", TypeID: "cloud_sql_instance", Name: "db", Metadata: json.RawMessage(`{}`)},
		{ID: "dev:firebase_rtdb:rt", TypeID: "firebase_rtdb", Name: "rt", Metadata: json.RawMessage(`{"cmek":"k"}`)},
		{ID: "dev:service:api", TypeID: "service", Name: "api", Metadata: json.RawMessage(`{}`)},
	} {
		e.Env = "dev"
		store.addEntity(e)
	}
	policy := icg.Policy{ID: "p-class", Severity: icg.SeverityViolation, Active: true,
		Rule: json.RawMessage(`{"for_class":"datastore","condition":"metadata.cmek != null"}`)}
	ev := icgapp.NewICGEvaluator(store, &fakePolicyStore{policies: []icg.Policy{policy}})
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	got := strings.Join(runKeys(report.Runs, "p-class"), ";")
	if !strings.Contains(got, "dev:cloud_sql_instance:db|fail") || !strings.Contains(got, "dev:firebase_rtdb:rt|pass") || strings.Contains(got, "dev:service:api") {
		t.Fatalf("for_class runs: got %s", got)
	}
	if len(report.Integrity) != 0 {
		t.Fatalf("each type is mapped, so no finding: got %+v", report.Integrity)
	}

	for id, want := range map[string]string{"dev:cloud_sql_instance:db": "fail", "dev:service:api": ""} {
		one, err := ev.EvaluateEntity(context.Background(), testWorkspaceID, id)
		if err != nil {
			t.Fatalf("evaluate entity %s: %v", id, err)
		}
		keys := runKeys(one.Runs, "p-class")
		switch {
		case want == "" && strings.Contains(strings.Join(keys, ";"), id):
			// Outside the class there is no run on the entity, only the not-evaluated skip, as for for_type.
			t.Fatalf("entity %s is not a datastore, got runs %v", id, keys)
		case want != "" && (len(keys) != 1 || !strings.HasPrefix(keys[0], id+"|"+want)):
			t.Fatalf("entity %s: want one %s run, got %v", id, want, keys)
		}
	}
}
