package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeOntologyWF struct {
	scopeImpact DerivedOntologyImpact
	diffImpact  DerivedOntologyImpact
	scopeCalls  int
	diffCalls   int
}

func (f *fakeOntologyWF) AnalyzeScopeImpact(_ context.Context, _ string, _ kanban.Card) (DerivedOntologyImpact, error) {
	f.scopeCalls++
	return f.scopeImpact, nil
}

func (f *fakeOntologyWF) AnalyzeDiffGate(_ context.Context, _ string, _ kanban.Card) (DerivedOntologyImpact, error) {
	f.diffCalls++
	return f.diffImpact, nil
}

type cardMetaAdapter struct {
	*fakeCardRepo
}

func (m *cardMetaAdapter) GetMetadata(ctx context.Context, id, key string) (string, error) {
	c, err := m.GetCard(ctx, id)
	if err != nil {
		return "", err
	}
	return c.Metadata[key], nil
}

func (m *cardMetaAdapter) SetMetadata(ctx context.Context, id, key, value string) error {
	c, err := m.GetCard(ctx, id)
	if err != nil {
		return err
	}
	if c.Metadata == nil {
		c.Metadata = make(map[string]string)
	}
	c.Metadata[key] = value
	return m.SaveCard(ctx, c)
}

func TestCardService_AutoAttachScopeOntologyOnReady(t *testing.T) {
	repo := &cardMetaAdapter{fakeCardRepo: newFakeCardRepo()}
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:          "CD-WF-1",
		WorkspaceID: "secondary-ws",
		Title:       "Harden auth check",
		Status:      kanban.StatusGrooming,
	})
	wf := &fakeOntologyWF{
		scopeImpact: DerivedOntologyImpact{
			RuleIDs:         []string{"BR-AUTH-01"},
			InvariantIDs:    []string{"INV-TENANT-01"},
			CriticalRuleIDs: []string{"BR-AUTH-01"},
			HighRisk:        true,
		},
	}
	svc := NewCardService(CardPorts{
		Reader: repo, Writer: repo, Criteria: repo, Links: repo,
		Board: &fakeBoardRepo{}, Gates: newFakeGateRepo(), Metadata: repo,
		OntologyWorkflow: wf,
	}, newClock(), "secondary-ws")

	if err := svc.Move(context.Background(), "CD-WF-1", kanban.StatusReady); err != nil {
		t.Fatalf("expected ready move to succeed, got %v", err)
	}
	if wf.scopeCalls != 1 {
		t.Fatalf("expected AnalyzeScopeImpact called once, got %d", wf.scopeCalls)
	}
	got, _ := repo.GetCard(context.Background(), "CD-WF-1")
	if got.Metadata["derived_rule_refs"] != "BR-AUTH-01" {
		t.Fatalf("expected derived_rule_refs=BR-AUTH-01, got %q", got.Metadata["derived_rule_refs"])
	}
	if got.Metadata["risk_tier"] != "high" || got.Metadata["playbook_strict"] != "true" {
		t.Fatalf("expected high risk and playbook_strict=true, got %+v", got.Metadata)
	}
}

func TestCardService_DiffOntologyGateBlocksWithoutManualRuleTag(t *testing.T) {
	repo := &cardMetaAdapter{fakeCardRepo: newFakeCardRepo()}
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:          "CD-WF-2",
		WorkspaceID: "secondary-ws",
		Title:       "Refactor handler",
		Status:      kanban.StatusDoing,
	})
	wf := &fakeOntologyWF{
		diffImpact: DerivedOntologyImpact{
			CriticalRuleIDs:   []string{"BR-LEDGER-01"},
			DriftedIDs:        []string{"BR-LEDGER-01"},
			ConformanceErrors: []string{"ddd-layering: pkg.X (domain imports infra)"},
		},
	}
	svc := NewCardService(CardPorts{
		Reader: repo, Writer: repo, Criteria: repo, Links: repo,
		Board: &fakeBoardRepo{}, Gates: newFakeGateRepo(), Metadata: repo,
		OntologyWorkflow: wf,
	}, newClock(), "secondary-ws")

	err := svc.Move(context.Background(), "CD-WF-2", kanban.StatusReview)
	if !errors.Is(err, ErrOntologyGateBlocked) {
		t.Fatalf("expected ErrOntologyGateBlocked without manual opt-in, got %v", err)
	}
	got, _ := repo.GetCard(context.Background(), "CD-WF-2")
	if got.Metadata["derived_rule_refs"] != "BR-LEDGER-01" {
		t.Fatalf("expected derived_rule_refs persisted on block, got %q", got.Metadata["derived_rule_refs"])
	}
}

func TestCardService_DiffOntologyGatePassesOnCleanDiff(t *testing.T) {
	repo := &cardMetaAdapter{fakeCardRepo: newFakeCardRepo()}
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:          "CD-WF-3",
		WorkspaceID: "ukar",
		Title:       "Docs update",
		Status:      kanban.StatusDoing,
	})
	wf := &fakeOntologyWF{diffImpact: DerivedOntologyImpact{}}
	svc := NewCardService(CardPorts{
		Reader: repo, Writer: repo, Criteria: repo, Links: repo,
		Board: &fakeBoardRepo{}, Gates: newFakeGateRepo(), Metadata: repo,
		OntologyWorkflow: wf,
	}, newClock(), "ukar")

	if err := svc.Move(context.Background(), "CD-WF-3", kanban.StatusReview); err != nil {
		t.Fatalf("expected clean diff to pass review gate, got %v", err)
	}
}
