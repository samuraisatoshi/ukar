package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// fakeVaultRAG is a configurable VaultRAGPort for unit tests.
type fakeVaultRAG struct {
	hits []VaultHit
	err  error
}

func (f *fakeVaultRAG) Search(_ context.Context, _, _ string, _ int) ([]VaultHit, error) {
	return f.hits, f.err
}

// vaultCard builds a backlog card with a non-empty ID — NewGate rejects an
// empty card ID, so block fixtures must carry one.
func vaultCard(id, title string) kanban.Card {
	return kanban.Card{ID: id, Title: title, Description: "scope description", Status: kanban.StatusBacklog}
}

// vhit builds a VaultHit with sensible defaults; only title/score vary per case.
func vhit(title string, score float32) VaultHit {
	return VaultHit{Score: score, Title: title, CardID: "CD-100", EpicID: "EP-010", Source: "vault/scope.md"}
}

// ---------------------------------------------------------------------------
// Blocking cases (score >= 0.82 -> required gate)
// ---------------------------------------------------------------------------

func TestVault_ExactThreshold_Blocks(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Existing Scope", 0.82)}}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-001", "novo scope doc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate == nil {
		t.Fatal("score 0.82 (exact threshold) should block")
	}
	if gate.Name != "vault-similarity" {
		t.Errorf("gate.Name = %q, want vault-similarity", gate.Name)
	}
	if gate.Phase != "grooming" {
		t.Errorf("gate.Phase = %q, want grooming", gate.Phase)
	}
	if !strings.Contains(gate.Description, "Existing Scope") {
		t.Errorf("gate description should contain the matched title, got: %s", gate.Description)
	}
	if advisory != "" {
		t.Errorf("blocking gate should not emit advisory, got: %s", advisory)
	}
}

func TestVault_HighScore_Blocks(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Near Duplicate", 0.95)}}}
	gate, _, err := g.check(context.Background(), vaultCard("CD-002", "near duplicate scope"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate == nil {
		t.Fatal("score 0.95 should block")
	}
	if gate.Name != "vault-similarity" {
		t.Errorf("gate.Name = %q, want vault-similarity", gate.Name)
	}
}

func TestVault_BlocksOnSecondHit(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{
		vhit("Partial Overlap", 0.80), // advisory range, not blocking
		vhit("Blocking Match", 0.85),  // blocks here
	}}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-003", "scope doc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate == nil {
		t.Fatal("second hit >= 0.82 should block")
	}
	if advisory != "" {
		t.Errorf("blocking gate should not emit advisory, got: %s", advisory)
	}
	if !strings.Contains(gate.Description, "Blocking Match") {
		t.Errorf("gate should reference the blocking hit, got: %s", gate.Description)
	}
	if strings.Contains(gate.Description, "Partial Overlap") {
		t.Errorf("gate should not reference the advisory-range hit, got: %s", gate.Description)
	}
}

func TestVault_DifferentDomain_StillBlocks(t *testing.T) {
	c := vaultCard("CD-004", "scope doc")
	c.Metadata = map[string]string{"domain": "infra"}
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Cross Domain Scope", 0.82)}}}
	gate, _, err := g.check(context.Background(), c)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate == nil {
		t.Fatal("score 0.82 should block regardless of card domain")
	}
	if gate.Name != "vault-similarity" {
		t.Errorf("gate.Name = %q, want vault-similarity", gate.Name)
	}
}

func TestVault_PublicEntryPoint_Blocks(t *testing.T) {
	port := &fakeVaultRAG{hits: []VaultHit{vhit("Existing Doc", 0.90)}}
	gate, advisory, err := CheckVaultSimilarity(context.Background(), vaultCard("CD-005", "scope doc"), port)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate == nil {
		t.Fatal("CheckVaultSimilarity should return a non-nil gate for score 0.90")
	}
	if gate.Name != "vault-similarity" {
		t.Errorf("gate.Name = %q, want vault-similarity", gate.Name)
	}
	if advisory != "" {
		t.Errorf("blocking gate should not emit advisory, got: %s", advisory)
	}
}

// ---------------------------------------------------------------------------
// Passing cases (no block)
// ---------------------------------------------------------------------------

func TestVault_JustBelowThreshold_Advisory(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Partial Match", 0.81)}}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-006", "scope doc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate != nil {
		t.Error("score 0.81 (< 0.82) must not block")
	}
	if advisory == "" {
		t.Error("0.70 <= 0.81 < 0.82 should emit an advisory")
	}
	if !strings.Contains(advisory, "similar") {
		t.Errorf("advisory should mention similarity, got: %s", advisory)
	}
}

func TestVault_AdvisoryThreshold_Advisory(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Loosely Related", 0.70)}}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-007", "scope doc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate != nil {
		t.Error("score 0.70 must not block")
	}
	if advisory == "" {
		t.Error("score 0.70 (exact advisory threshold) should emit an advisory")
	}
	if !strings.Contains(advisory, "similar") {
		t.Errorf("advisory should mention similarity, got: %s", advisory)
	}
}

func TestVault_BelowAdvisory_Silent(t *testing.T) {
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{hits: []VaultHit{vhit("Unrelated", 0.69)}}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-008", "scope doc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gate != nil {
		t.Error("score 0.69 (< 0.70) must not block")
	}
	if advisory != "" {
		t.Errorf("score 0.69 should be silent, got advisory: %s", advisory)
	}
}

func TestVault_NilPort_Silent(t *testing.T) {
	gate, advisory, err := CheckVaultSimilarity(context.Background(), vaultCard("CD-009", "scope doc"), nil)
	if err != nil {
		t.Fatalf("nil port must not error, got: %v", err)
	}
	if gate != nil {
		t.Error("nil port should never block")
	}
	if advisory != "" {
		t.Errorf("nil port should be silent, got advisory: %s", advisory)
	}
}

func TestVault_SearchError_Propagates(t *testing.T) {
	sentinel := errors.New("vault rag unavailable")
	g := &vaultSimilarityGate{rag: &fakeVaultRAG{err: sentinel}}
	gate, advisory, err := g.check(context.Background(), vaultCard("CD-010", "scope doc"))
	if err == nil {
		t.Fatal("search error should be propagated")
	}
	if gate != nil {
		t.Error("search error must not produce a gate")
	}
	if advisory != "" {
		t.Errorf("search error must not produce an advisory, got: %s", advisory)
	}
}
