package main

import (
	"context"
	"strings"
	"testing"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

func TestFilterHighPrecisionConformance_SkipsOrphanEntityAndScopesOntoRules(t *testing.T) {
	results := []domainmap.ConformanceResult{
		{
			Rule:       "orphan-entity",
			Passed:     false,
			Violations: []domainmap.Violation{{FQN: "ontologyBridge.EmitCardOntology", Message: "false positive"}},
		},
		{
			Rule:   "ddd-layering",
			Passed: false,
			Violations: []domainmap.Violation{
				{FQN: "internal/domain/foo", Message: "imports infra"},
				{FQN: "internal/domain/foo_other/bar.go", Message: "sibling dir should not match"},
				{FQN: "internal/domain/unrelated", Message: "legacy violation"},
			},
		},
		{
			Rule:   "onto-rules-enforced-and-verified",
			Passed: false,
			Violations: []domainmap.Violation{
				{FQN: "BR-UNRELATED", Message: "missing enforced_by"},
				{FQN: "BR-TOUCHED", Message: "edge is drifted"},
			},
		},
		{
			Rule:   "onto-critical-security-roles-mapped",
			Passed: false,
			Violations: []domainmap.Violation{
				{FQN: "pkg.UnrelatedHandler", Message: "unmapped"},
				{FQN: "pkg.TouchedHandler", Message: "unmapped"},
			},
		},
	}

	got := filterHighPrecisionConformance(
		results,
		map[string]struct{}{"BR-TOUCHED": {}},
		[]string{"pkg.TouchedHandler"},
		[]string{"internal/domain/foo/service.go"},
	)
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "orphan-entity") {
		t.Fatalf("expected orphan-entity skipped until go/types fix, got %s", joined)
	}
	if strings.Contains(joined, "BR-UNRELATED") || strings.Contains(joined, "pkg.UnrelatedHandler") || strings.Contains(joined, "internal/domain/unrelated") || strings.Contains(joined, "foo_other") {
		t.Fatalf("expected unrelated violations filtered out, got %s", joined)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 high-precision scoped violations, got %d: %v", len(got), got)
	}
}

type memOntoNodeRepo struct{ nodes map[string]ontodomain.OntologyNode }

func (r *memOntoNodeRepo) UpsertNode(_ context.Context, n ontodomain.OntologyNode) error {
	r.nodes[n.WorkspaceID+":"+n.ID] = n
	return nil
}
func (r *memOntoNodeRepo) GetNode(_ context.Context, ws, id string) (ontodomain.OntologyNode, error) {
	n, ok := r.nodes[ws+":"+id]
	if !ok {
		return ontodomain.OntologyNode{}, ontodomain.ErrNotFound
	}
	return n, nil
}
func (r *memOntoNodeRepo) ListNodes(_ context.Context, _ string, _ ontodomain.NodeFilter) ([]ontodomain.OntologyNode, error) {
	return nil, nil
}
func (r *memOntoNodeRepo) DeleteNode(_ context.Context, ws, id string) error {
	delete(r.nodes, ws+":"+id)
	return nil
}

func TestCheckCardCompleteness_EnforcesDerivedRuleRefsWithoutManualTag(t *testing.T) {
	repo := &memOntoNodeRepo{nodes: map[string]ontodomain.OntologyNode{
		"ws-1:BR-DERIVED-01": {
			ID:          "BR-DERIVED-01",
			WorkspaceID: "ws-1",
			Kind:        ontodomain.NodeBusinessRule,
			Title:       "Critical derived rule",
			Status:      ontodomain.StatusPlanned,
			Criticality: ontodomain.CriticalityCritical,
		},
	}}
	svc := ontoapp.NewService(repo, nil, ontodomain.TBox{})
	adapter := newOntologySprint6Adapter(nil, svc)
	card := kanban.Card{
		ID:          "CD-1",
		WorkspaceID: "ws-1",
		Metadata:    map[string]string{"derived_rule_refs": "BR-DERIVED-01"},
	}
	missing, err := adapter.CheckCardCompleteness(context.Background(), "ws-1", card)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(missing) != 1 || !strings.Contains(missing[0], "BR-DERIVED-01") {
		t.Fatalf("expected BR-DERIVED-01 to block completeness, got %v", missing)
	}
}
