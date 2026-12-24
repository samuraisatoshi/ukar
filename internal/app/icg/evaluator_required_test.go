package icgapp_test

import (
	"context"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// CD-ICG-SA-POLICY-OF-RECORD, task T01: the option required of the rule kind metadata_not_in.

const legacySA = "acme-api-service@acme-api-dev.iam.gserviceaccount.com"

func notInRule(required any) map[string]any {
	rule := map[string]any{
		"check": "metadata_not_in", "for_type": "service", "field": "service_account",
		"forbidden_values": []string{legacySA}, "message": "use a dedicated account",
	}
	if required != nil {
		rule["required"] = required
	}
	return rule
}

// evalOne evaluates one service entity with the given metadata against the rule and returns the report.
func evalOne(t *testing.T, rule map[string]any, typeID string, meta map[string]any) icgapp.EvalReport {
	t.Helper()
	store := newFakeStore()
	store.addEntity(entity("e-1", typeID, "dev", "core-api", meta))
	ps := &fakePolicyStore{policies: []icg.Policy{makePolicy(t, "p-1", icg.DomainIAM, icg.SeverityViolation, rule)}}
	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return report
}

func failDetail(r icgapp.EvalReport) string {
	for _, run := range r.Runs {
		if run.Status == "fail" {
			return run.Detail
		}
	}
	return ""
}

func TestMetadataNotIn_RequiredFailsAnEmptyValue(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"key absent":       {"other": "x"},
		"no metadata":      nil,
		"null":             {"service_account": nil},
		"empty string":     {"service_account": ""},
		"string of spaces": {"service_account": "   "},
	} {
		t.Run(name, func(t *testing.T) {
			r := evalOne(t, notInRule(true), "service", meta)
			if r.Violations != 1 || r.Pass != 0 {
				t.Fatalf("violations=%d pass=%d, want 1 violation", r.Violations, r.Pass)
			}
			if d := failDetail(r); !strings.Contains(d, "is empty") || !strings.Contains(d, "use a dedicated account") {
				t.Errorf("detail %q must say that the value is empty and carry the message", d)
			}
		})
	}
}

func TestMetadataNotIn_RequiredStillFailsAForbiddenValue(t *testing.T) {
	r := evalOne(t, notInRule(true), "service", map[string]any{"service_account": legacySA})
	if r.Violations != 1 {
		t.Fatalf("violations=%d, want 1", r.Violations)
	}
	if d := failDetail(r); !strings.Contains(d, "forbidden value") || !strings.Contains(d, legacySA) {
		t.Errorf("detail %q must name the forbidden value", d)
	}
}

func TestMetadataNotIn_RequiredPassesAnyOtherValue(t *testing.T) {
	for _, v := range []string{"svc-core-api@acme-api-dev.iam.gserviceaccount.com", "svc-web@acme-api-prod.iam.gserviceaccount.com", "x"} {
		r := evalOne(t, notInRule(true), "service", map[string]any{"service_account": v})
		if r.Violations != 0 || r.Pass != 1 {
			t.Errorf("value %q: violations=%d pass=%d, want a pass", v, r.Violations, r.Pass)
		}
	}
}

// Without the option the rule behaves as before: an empty value passes.
func TestMetadataNotIn_WithoutRequiredAnEmptyValuePasses(t *testing.T) {
	for name, required := range map[string]any{"absent": nil, "false": false} {
		t.Run(name, func(t *testing.T) {
			for _, meta := range []map[string]any{nil, {"service_account": ""}, {"service_account": nil}} {
				if r := evalOne(t, notInRule(required), "service", meta); r.Violations != 0 || r.Pass != 1 {
					t.Errorf("meta %v: violations=%d pass=%d, want a pass", meta, r.Violations, r.Pass)
				}
			}
			if r := evalOne(t, notInRule(required), "service", map[string]any{"service_account": legacySA}); r.Violations != 1 {
				t.Errorf("a forbidden value must still fail: violations=%d", r.Violations)
			}
		})
	}
}

// The rule applies to its for_type only: an entity of another type with no account is not checked.
func TestMetadataNotIn_RequiredDoesNotCheckAnotherType(t *testing.T) {
	r := evalOne(t, notInRule(true), "firebase_hosting_site", nil)
	if r.Violations != 0 {
		t.Errorf("violations=%d, want none for a type that the rule does not name", r.Violations)
	}
}
