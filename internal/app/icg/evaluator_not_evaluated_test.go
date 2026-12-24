package icgapp_test

import (
	"context"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func policyIDs(list []icgapp.NotEvaluatedPolicy) map[string]string {
	out := map[string]string{}
	for _, n := range list {
		out[n.PolicyID] = n.Reason
	}
	return out
}

func TestNotEvaluated_APolicyWithNoEntityOfItsTypeIsNamedInTheSummary(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sql-has-backup", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "cloud_sql", "condition": "metadata.backup != null"}),
		makePolicy(t, "svc-exists", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service"}),
	}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if report.Violations != 0 {
		t.Fatalf("setup: want 0 violations, got %d", report.Violations)
	}
	got := policyIDs(report.NotEvaluated)
	if len(got) != 1 || !strings.Contains(got["sql-has-backup"], "cloud_sql") {
		t.Errorf("want only sql-has-backup named, with its type, got %+v", report.NotEvaluated)
	}
	if report.NotEvaluated[0].Env != "prod" || !strings.Contains(report.Notice, "not evaluated") || !strings.Contains(report.Notice, "does not mean compliant") {
		t.Errorf("the summary must carry the env and a notice, got %+v", report)
	}
}

func TestNotEvaluated_APolicyWithoutAForTypeNoLongerVanishesFromAnEmptyEnv(t *testing.T) {
	store := newFakeStore() // no entity at all
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "anything", icg.DomainIAM, icg.SeverityViolation, map[string]any{"condition": "metadata.owner != null"}),
	}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got := policyIDs(report.NotEvaluated); !strings.Contains(got["anything"], "no entities") {
		t.Errorf("want the policy listed as having no entities, got %+v", report.NotEvaluated)
	}
	if report.Skipped != 1 {
		t.Errorf("it must also count as skipped, got %d", report.Skipped)
	}
}

func TestNotEvaluated_EveryRuleKindReportsItWhenItHasNothingToCheck(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "entity-rule", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "absent"}),
		makePolicy(t, "relation-rule", icg.DomainIAM, icg.SeverityViolation, map[string]any{"check": "must_have_relation", "for_type": "absent", "must_have_relation": "x"}),
		makePolicy(t, "not-contains-rule", icg.DomainIAM, icg.SeverityViolation, map[string]any{"check": "metadata_not_contains", "for_type": "absent", "field": "f", "forbidden": "x"}),
		makePolicy(t, "not-in-rule", icg.DomainIAM, icg.SeverityViolation, map[string]any{"check": "metadata_not_in", "for_type": "absent", "field": "f", "forbidden_values": []string{"x"}}),
		makePolicy(t, "connector-rule", icg.DomainIAM, icg.SeverityViolation, map[string]any{"check": "requires_connector", "for_type": "service", "to_type": "redis", "via_type": "vpc_connector"}),
	}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	got := policyIDs(report.NotEvaluated)
	for _, id := range []string{"entity-rule", "relation-rule", "not-contains-rule", "not-in-rule", "connector-rule"} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s had nothing to check and must be named, got %+v", id, report.NotEvaluated)
		}
	}
	if !strings.Contains(got["connector-rule"], "no consumers") {
		t.Errorf("the connector rule must say it found no consumers, got %q", got["connector-rule"])
	}
}

func TestNotEvaluated_OtherSkipsAreNotReportedAsNotEvaluated(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "only-in-dev", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service", "env_filter": "dev"}),
		makePolicy(t, "not-in-prod", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service", "env_exclude": "prod"}),
		makePolicy(t, "parity", icg.DomainIAM, icg.SeverityViolation, map[string]any{"check": "schema_parity", "entity_types": []string{"service"}}),
	}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if report.Skipped != 3 {
		t.Fatalf("setup: want 3 skipped, got %d", report.Skipped)
	}
	if len(report.NotEvaluated) != 0 || report.Notice != "" {
		t.Errorf("an env filter, an env exclusion and a missing reference env are not 'nothing to check', got %+v", report)
	}
}

func TestNotEvaluated_AllEnvsCombinesTheListAcrossEnvs(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	store.addEntity(entity("dev:service:api", "service", "dev", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sql-has-backup", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "cloud_sql"}),
	}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateAllEnvs(context.Background(), testWorkspaceID)
	if err != nil {
		t.Fatalf("evaluate all: %v", err)
	}
	envs := map[string]bool{}
	for _, n := range report.NotEvaluated {
		envs[n.Env] = true
	}
	if len(report.NotEvaluated) != 2 || !envs["prod"] || !envs["dev"] || report.Notice == "" {
		t.Errorf("want the policy named once per env with a notice, got %+v", report)
	}
}

func TestNotEvaluated_TheReportListsThemFromTheGraphWithoutStoredRuns(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "sql-has-backup", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "cloud_sql"}),
		makePolicy(t, "svc-exists", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service"}),
	}}
	svc := icgapp.NewService(store, ps)

	// No evaluation ran, so nothing was stored: the report must still say so.
	for _, env := range []string{"prod", ""} {
		report, err := svc.ComplianceReport(context.Background(), testWorkspaceID, "", env)
		if err != nil {
			t.Fatalf("report env %q: %v", env, err)
		}
		got := policyIDs(report.NotEvaluated)
		if len(got) != 1 || got["sql-has-backup"] == "" || report.Notice == "" || report.Total != 0 {
			t.Errorf("env %q: want sql-has-backup named with a notice next to a zero total, got %+v", env, report)
		}
	}
}

func TestNotEvaluated_ASoundGraphWithEverythingEvaluatedCarriesNoNotice(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{
		makePolicy(t, "svc-exists", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service"}),
	}}
	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil || len(report.NotEvaluated) != 0 || report.Notice != "" {
		t.Errorf("nothing was skipped, so nothing may be flagged: %+v (%v)", report, err)
	}
}
