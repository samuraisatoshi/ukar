package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// fakeVaultCtxPort is a minimal VaultRAGPort fake for context brief tests.
type fakeVaultCtxPort struct {
	hits []VaultHit
	err  error
}

func (f *fakeVaultCtxPort) Search(_ context.Context, _, _ string, _ int) ([]VaultHit, error) {
	return f.hits, f.err
}

func ctxCard(id, title, domain string) kanban.Card {
	c := kanban.Card{ID: id, Title: title}
	c.Metadata = map[string]string{"domain": domain}
	return c
}

func TestVaultContextBrief_NilPort(t *testing.T) {
	if got := vaultContextBrief(context.Background(), ctxCard("CD-1", "title", "rag"), nil); got != "" {
		t.Errorf("nil port: got %q, want empty", got)
	}
}

func TestVaultContextBrief_EmptyVault(t *testing.T) {
	port := &fakeVaultCtxPort{}
	if got := vaultContextBrief(context.Background(), ctxCard("CD-1", "title", "rag"), port); got != "" {
		t.Errorf("empty vault: got %q, want empty", got)
	}
}

func TestVaultContextBrief_SearchError(t *testing.T) {
	port := &fakeVaultCtxPort{err: errors.New("search failed")}
	if got := vaultContextBrief(context.Background(), ctxCard("CD-1", "title", "rag"), port); got != "" {
		t.Errorf("error: got %q, want empty (non-blocking)", got)
	}
}

func TestVaultContextBrief_BelowThreshold(t *testing.T) {
	port := &fakeVaultCtxPort{hits: []VaultHit{{Score: 0.59, Title: "Low score doc"}}}
	if got := vaultContextBrief(context.Background(), ctxCard("CD-1", "title", "rag"), port); got != "" {
		t.Errorf("below threshold: got %q, want empty", got)
	}
}

func TestVaultContextBrief_IncludesRelevantHits(t *testing.T) {
	port := &fakeVaultCtxPort{hits: []VaultHit{
		{Score: 0.88, Title: "Vault Walker Design", CardID: "CD-838"},
		{Score: 0.75, Title: "Metadata Enricher", CardID: "CD-839"},
	}}
	got := vaultContextBrief(context.Background(), ctxCard("CD-1", "RAG vault", "rag"), port)
	if !strings.HasPrefix(got, "vault-context:") {
		t.Errorf("got %q, want prefix vault-context:", got)
	}
	if !strings.Contains(got, "CD-838") {
		t.Errorf("missing CD-838 in %q", got)
	}
	if !strings.Contains(got, "0.88") {
		t.Errorf("missing score in %q", got)
	}
}

func TestVaultContextBrief_CapsAt3Hits(t *testing.T) {
	hits := []VaultHit{
		{Score: 0.95, Title: "Doc1", CardID: "CD-1"},
		{Score: 0.90, Title: "Doc2", CardID: "CD-2"},
		{Score: 0.85, Title: "Doc3", CardID: "CD-3"},
		{Score: 0.80, Title: "Doc4", CardID: "CD-4"},
	}
	port := &fakeVaultCtxPort{hits: hits}
	got := vaultContextBrief(context.Background(), ctxCard("CD-X", "title", "rag"), port)
	if strings.Contains(got, "CD-4") {
		t.Errorf("should cap at 3 hits, but CD-4 appeared: %q", got)
	}
	if !strings.Contains(got, "CD-3") {
		t.Errorf("should include CD-3: %q", got)
	}
}

func TestGovernanceService_VaultContextInBacklog(t *testing.T) {
	port := &fakeVaultCtxPort{hits: []VaultHit{
		{Score: 0.80, Title: "Related Scope Doc", CardID: "CD-838"},
	}}
	cr := newFakeCardRepo()
	gr := newFakeGateRepo()
	c, _ := kanban.NewCard("CD-99", "", "New RAG feature", "desc", kanban.PriorityHigh, newClock().Now(), nil)
	c.Status = kanban.StatusBacklog
	_ = cr.SaveCard(context.Background(), c)

	svc := NewGovernanceService(cr, gr, newClock(), nil, nil, nil).WithVaultContext(port)

	action, err := svc.NextStep(context.Background(), "CD-99")
	if err != nil {
		t.Fatalf("NextStep: %v", err)
	}
	if !strings.Contains(action.Advisory, "vault-context:") {
		t.Errorf("Advisory missing vault-context: got %q", action.Advisory)
	}
}

func TestGovernanceService_VaultContextNilPortNoAdvisory(t *testing.T) {
	cr := newFakeCardRepo()
	gr := newFakeGateRepo()
	c, _ := kanban.NewCard("CD-99", "", "New feature", "desc", kanban.PriorityHigh, newClock().Now(), nil)
	c.Status = kanban.StatusBacklog
	_ = cr.SaveCard(context.Background(), c)

	svc := NewGovernanceService(cr, gr, newClock(), nil, nil, nil)

	action, err := svc.NextStep(context.Background(), "CD-99")
	if err != nil {
		t.Fatalf("NextStep: %v", err)
	}
	if strings.Contains(action.Advisory, "vault-context:") {
		t.Errorf("nil port should produce no vault advisory, got %q", action.Advisory)
	}
}
