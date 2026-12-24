package icgapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// runKeys gives the runs of one policy without id and time, for an order-free compare.
func runKeys(runs []icg.ComplianceRun, policyID string) []string {
	var out []string
	for _, r := range runs {
		if r.PolicyID == policyID {
			out = append(out, fmt.Sprintf("%s|%s|%s", r.EntityID, r.Status, r.Detail))
		}
	}
	sort.Strings(out)
	return out
}

// TestIntegrityKeepsOldVerdicts is the mutation check of the invariant: a broken rule changes no run, count or status.
// An unknown check must give the runs of the entity and metadata evaluator, as it did before. A bad rule gives no run.
func TestIntegrityKeepsOldVerdicts(t *testing.T) {
	build := func(policies ...icg.Policy) (*fakeStore, *icgapp.ICGEvaluator) {
		store := newFakeStore()
		store.addEntity(icg.Entity{ID: "dev:service:a", TypeID: "service", Env: "dev", Name: "a", Metadata: json.RawMessage(`{"vpc_connector":"c"}`)})
		store.addEntity(icg.Entity{ID: "dev:service:b", TypeID: "service", Env: "dev", Name: "b", Metadata: json.RawMessage(`{}`)})
		return store, icgapp.NewICGEvaluator(store, &fakePolicyStore{policies: policies})
	}
	cond := `"for_type":"service","condition":"metadata.vpc_connector != null"`
	policy := func(id, rule string) icg.Policy {
		return icg.Policy{ID: id, Severity: icg.SeverityViolation, Active: true, Rule: json.RawMessage(rule)}
	}

	_, before := build(policy("p-unknown", `{`+cond+`}`))
	want, err := before.EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("evaluate the default check: %v", err)
	}
	store, after := build(policy("p-unknown", `{"check":"must_be_encrypted",`+cond+`}`), policy("p-bad", `{"for_type":5}`))
	got, err := after.EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("evaluate the unknown check: %v", err)
	}
	if got.Violations != want.Violations || got.Pass != want.Pass || got.Warnings != want.Warnings || got.Skipped != want.Skipped {
		t.Fatalf("counts changed: want %+v, got %+v", want, got)
	}
	if a, b := strings.Join(runKeys(want.Runs, "p-unknown"), ";"), strings.Join(runKeys(got.Runs, "p-unknown"), ";"); a != b {
		t.Fatalf("runs changed: want %s, got %s", a, b)
	}
	if n := len(runKeys(got.Runs, "p-bad")); n != 0 {
		t.Fatalf("the bad rule must give no run, got %d", n)
	}
	if s := store.entities["dev:service:b"].ComplianceStatus; s != icg.StatusNonCompliant {
		t.Fatalf("entity status changed: %q", s)
	}
	var kinds []string
	for _, f := range got.Integrity {
		kinds = append(kinds, f.PolicyID+":"+f.Kind+":"+f.Status)
	}
	if k := strings.Join(kinds, ","); k != "p-bad:"+icgapp.KindBadRuleJSON+":not_evaluated,p-unknown:"+icgapp.KindUnknownCheck+":not_evaluated" {
		t.Fatalf("want the two findings in the integrity section, got %q", k)
	}
	if len(want.Integrity) != 0 {
		t.Fatalf("a sound rule must give no finding, got %v", want.Integrity)
	}
}

// TestComplianceReportKeepsOldSections proves that a broken rule changes no old section of the grouped report.
// The differential does not capture ComplianceReport, so this test covers it.
func TestComplianceReportKeepsOldSections(t *testing.T) {
	report := func(policies ...icg.Policy) icgapp.GroupedReport {
		store := newFakeStore()
		store.addEntity(icg.Entity{ID: "dev:service:a", TypeID: "service", Env: "dev", Name: "a", Metadata: json.RawMessage(`{}`)})
		svc := icgapp.NewService(store, &fakePolicyStore{policies: policies})
		if _, err := svc.ComplianceEval(context.Background(), testWorkspaceID, "", "dev", ""); err != nil {
			t.Fatalf("compliance eval: %v", err)
		}
		r, err := svc.ComplianceReport(context.Background(), testWorkspaceID, "", "dev")
		if err != nil {
			t.Fatalf("compliance report: %v", err)
		}
		return r
	}
	sound := icg.Policy{ID: "p-sound", Severity: icg.SeverityViolation, Active: true, Rule: json.RawMessage(`{"for_type":"service","condition":"metadata.vpc_connector != null"}`)}
	bad := icg.Policy{ID: "p-bad", Severity: icg.SeverityViolation, Active: true, Rule: json.RawMessage(`{"for_type":5}`)}

	want, got := report(sound), report(sound, bad)
	old := func(r icgapp.GroupedReport) string {
		b, _ := json.Marshal([]any{r.Violations, r.Warnings, r.Total, r.InvalidEntities, r.NotEvaluated, r.Notice})
		return string(b)
	}
	if old(want) != old(got) {
		t.Fatalf("old sections changed:\nwant %s\ngot  %s", old(want), old(got))
	}
	if len(want.Integrity) != 0 || len(got.Integrity) != 1 || got.Integrity[0].Kind != icgapp.KindBadRuleJSON {
		t.Fatalf("want one bad_rule_json finding only with the bad rule, got %v and %v", want.Integrity, got.Integrity)
	}
}
