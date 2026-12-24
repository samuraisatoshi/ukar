package icgapp_test

import (
	"context"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// reportedEntity has the shape found on acme-api: id says pubsub_topic, type is service_account,
// metadata is only a free-text note, stored status is compliant.
func reportedEntity() icg.Entity {
	e := entity("dev:pubsub_topic:placeholder-competitor-approval-not-applicable", "service_account", "dev",
		"ERRO-IGNORAR-entrada-acidental",
		map[string]any{"note": "ERRO: entrada criada por engano (chamada acidental do agent, sem tool de delete disponivel no ICG). Nao representa nenhum recurso real."})
	e.ComplianceStatus = icg.StatusCompliant
	return e
}

func statusOf(store *fakeStore, id string) icg.ComplianceStatus {
	return store.entities[id].ComplianceStatus
}

func validityRuns(store *fakeStore) []icg.ComplianceRun {
	var out []icg.ComplianceRun
	for _, r := range store.complianceDB {
		if r.PolicyID == icg.EntityValidityPolicyID {
			out = append(out, r)
		}
	}
	return out
}

func TestValidity_TheReportedEntityIsNotCompliantEvenWhenAPolicyPassesIt(t *testing.T) {
	store := newFakeStore()
	bad := reportedEntity()
	store.addEntity(bad)
	// A policy for its (wrong) type that passes it: before this check the entity stayed compliant.
	ps := &fakePolicyStore{policies: []icg.Policy{makePolicy(t, "sa-exists", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service_account"})}}

	report, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got := statusOf(store, bad.ID); got != icg.StatusWarning {
		t.Errorf("the reported entity must be a warning, not %q", got)
	}
	if report.Warnings != 1 || report.Violations != 0 {
		t.Errorf("want 1 warning and no violation, got %+v", report)
	}
	if store.gate.Status == icg.GateClosed {
		t.Error("a record-integrity warning must not close the env gate")
	}
	runs := validityRuns(store)
	if len(runs) != 1 || runs[0].Status != "fail" || runs[0].EntityID != bad.ID || !strings.Contains(runs[0].Detail, "pubsub_topic") {
		t.Errorf("want one failing validity run naming the contradiction, got %+v", runs)
	}
}

func TestValidity_AnInvalidEntityWithNoApplicablePolicyStillStopsBeingCompliant(t *testing.T) {
	store := newFakeStore()
	bad := reportedEntity() // stored as compliant
	store.addEntity(bad)

	if _, err := icgapp.NewICGEvaluator(store, &fakePolicyStore{}).EvaluateEnv(context.Background(), testWorkspaceID, "dev"); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got := statusOf(store, bad.ID); got != icg.StatusWarning {
		t.Errorf("with no policy at all the stale compliant status must still be replaced, got %q", got)
	}
}

func TestValidity_EvaluatingASingleEntityAppliesTheSameCheck(t *testing.T) {
	store := newFakeStore()
	bad := reportedEntity()
	store.addEntity(bad)

	report, err := icgapp.NewICGEvaluator(store, &fakePolicyStore{}).EvaluateEntity(context.Background(), testWorkspaceID, bad.ID)
	if err != nil {
		t.Fatalf("evaluate entity: %v", err)
	}
	if report.Warnings != 1 || statusOf(store, bad.ID) != icg.StatusWarning {
		t.Errorf("want the entity flagged, got %+v status %q", report, statusOf(store, bad.ID))
	}
}

func TestValidity_OnlyAnExplicitInvalidKeyDeclaresInvalidity(t *testing.T) {
	cases := []struct {
		name     string
		meta     map[string]any
		wantFlag bool
	}{
		{"invalid true", map[string]any{"invalid": true}, true},
		{"invalid as the string true", map[string]any{"invalid": "true"}, true},
		{"invalid False", map[string]any{"invalid": false}, false},
		{"free text that says invalid", map[string]any{"note": "invalid, ERRO, placeholder, cache invalidation"}, false},
		{"no metadata", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			e := entity("dev:service:api", "service", "dev", "api", tc.meta)
			store.addEntity(e)
			ps := &fakePolicyStore{policies: []icg.Policy{makePolicy(t, "svc-exists", icg.DomainIAM, icg.SeverityViolation, map[string]any{"for_type": "service"})}}
			if _, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "dev"); err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			want := icg.StatusCompliant
			if tc.wantFlag {
				want = icg.StatusWarning
			}
			if got := statusOf(store, e.ID); got != want {
				t.Errorf("want status %q, got %q", want, got)
			}
		})
	}
}

func TestValidity_LegacyShapedIdsAndSoundEntitiesAreLeftAlone(t *testing.T) {
	store := newFakeStore()
	for _, e := range []icg.Entity{
		entity("dev:service:api", "service", "dev", "api", nil),    // three parts, type matches
		entity("qa-lb-backend", "load_balancer", "dev", "lb", nil), // legacy id, no type segment
		entity("dev-project", "project", "dev", "project", nil),    // legacy id
		entity("a:b:c:d", "service", "dev", "odd", nil),            // four parts, not the shape
	} {
		store.addEntity(e)
	}
	ps := &fakePolicyStore{policies: []icg.Policy{makePolicy(t, "any", icg.DomainIAM, icg.SeverityViolation, map[string]any{})}}

	if _, err := icgapp.NewICGEvaluator(store, ps).EvaluateEnv(context.Background(), testWorkspaceID, "dev"); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if runs := validityRuns(store); len(runs) != 0 {
		t.Errorf("no entity here is unsound, got validity runs %+v", runs)
	}
	for _, id := range []string{"dev:service:api", "qa-lb-backend", "dev-project", "a:b:c:d"} {
		if got := statusOf(store, id); got != icg.StatusCompliant {
			t.Errorf("%s must stay compliant, got %q", id, got)
		}
	}
}

func TestValidity_TheReportListsUnsoundEntitiesFromTheGraphAsItIsNow(t *testing.T) {
	store := newFakeStore()
	bad := reportedEntity()
	store.addEntity(bad)
	store.addEntity(entity("dev:service:api", "service", "dev", "api", nil))
	svc := icgapp.NewService(store, &fakePolicyStore{})

	// No evaluation has run, so no run was stored: the report must still show it.
	report, err := svc.ComplianceReport(context.Background(), testWorkspaceID, "", "dev")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if len(report.InvalidEntities) != 1 || report.InvalidEntities[0].EntityID != bad.ID ||
		!strings.Contains(strings.Join(report.InvalidEntities[0].Reasons, " "), "pubsub_topic") {
		t.Fatalf("want the reported entity listed with its reason, got %+v", report.InvalidEntities)
	}

	// Fixing the record makes it leave the list, even though stored runs are unchanged.
	fixed := bad
	fixed.TypeID = "pubsub_topic"
	store.addEntity(fixed)
	report, err = svc.ComplianceReport(context.Background(), testWorkspaceID, "", "dev")
	if err != nil || len(report.InvalidEntities) != 0 {
		t.Errorf("a corrected entity must leave the list, got %+v (%v)", report.InvalidEntities, err)
	}
}

func TestValidity_AStoredValidityRunShowsAsAWarningInTheGroupedReport(t *testing.T) {
	store := newFakeStore()
	store.addEntity(reportedEntity())
	svc := icgapp.NewService(store, &fakePolicyStore{})
	if _, err := svc.ComplianceEval(context.Background(), testWorkspaceID, "", "dev", ""); err != nil {
		t.Fatalf("eval: %v", err)
	}
	report, err := svc.ComplianceReport(context.Background(), testWorkspaceID, "", "dev")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if len(report.Violations) != 0 || len(report.Warnings) != 1 || report.Warnings[0].PolicyID != icg.EntityValidityPolicyID || report.Warnings[0].Severity != "warning" {
		t.Errorf("want exactly one warning group for the validity check, got %+v", report)
	}
}
