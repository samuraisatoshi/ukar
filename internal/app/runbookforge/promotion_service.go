package runbookforgeapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

// ErrPromotionRequiresHumanConfirmation is returned when Promote is called
// without by_human=true. There is no default: a missing/false by_human ALWAYS
// fails Promote, even when every other precondition is satisfied. This is the
// feature invariant — no code path registers a runbook without an explicit
// human call (the detector never calls the registrar).
var ErrPromotionRequiresHumanConfirmation = errors.New("runbookforge: promotion requires explicit human confirmation (by_human=true)")

// RunbookRegistrar is the narrow port Promote uses to register the promoted
// runbook — satisfied structurally by *runbookapp.Service. Kept narrow so the
// app layer depends on a capability, not the whole runbook service.
type RunbookRegistrar interface {
	Register(ctx context.Context, r runbook.Runbook) (runbook.Runbook, error)
}

// PromotionService implements the human-gated RunbookCandidate lifecycle:
// listing/reading candidates, and promoting (register a workspace-reusable
// runbook) / rejecting a candidate once ReuseCount>=2 confirms it.
//
// SECURITY: Promote is the ONLY method that calls the registrar, and it does so
// only after (1) byHuman==true, and (2) a fresh re-read from the Store confirms
// ReuseCount>=2 && Status==Draft. A fabricated discovery note or candidate row
// handed in by a caller carries no authority — the persisted row is the source
// of truth.
type PromotionService struct {
	store     runbookforge.Store
	registrar RunbookRegistrar
	indexer   RunbookIndexer // optional; nil disables post-promotion discovery indexing
}

// NewPromotionService wires a PromotionService.
func NewPromotionService(store runbookforge.Store, registrar RunbookRegistrar) *PromotionService {
	return &PromotionService{store: store, registrar: registrar}
}

// SetIndexer wires the (optional) discovery indexer: after a successful promotion
// the registered runbook's skeleton is indexed so a later intended op can
// discover it. nil (the default) disables indexing; indexing is best-effort and
// never fails the promotion, since the registered runbook is the source of truth
// and the vector index is a rebuildable derivative.
func (s *PromotionService) SetIndexer(i RunbookIndexer) { s.indexer = i }

// List returns a workspace's candidates filtered by status ("" = every status).
func (s *PromotionService) List(ctx context.Context, workspaceID string, status runbookforge.CandidateStatus) ([]runbookforge.RunbookCandidate, error) {
	candidates, err := s.store.ListCandidates(ctx, workspaceID, status)
	if err != nil {
		return nil, fmt.Errorf("runbookforge: list: %w", err)
	}
	return candidates, nil
}

// Get returns a single candidate by (workspaceID, id).
func (s *PromotionService) Get(ctx context.Context, workspaceID, id string) (runbookforge.RunbookCandidate, error) {
	c, err := s.store.GetCandidate(ctx, workspaceID, id)
	if err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: get: %w", err)
	}
	return c, nil
}

// Promote registers a workspace-reusable runbook from candidateID's op skeleton
// and marks the candidate Promoted — but only when byHuman is true and the
// freshly-reread candidate is ReadyForPromotion (ReuseCount>=2 && Status==draft).
// The registered runbook has a single step carrying the secret-free skeleton,
// requiring confirmation and running under the human's local shell authority;
// the human reviews and parametrizes the placeholders before running it.
func (s *PromotionService) Promote(ctx context.Context, workspaceID, candidateID string, byHuman bool) (runbookforge.RunbookCandidate, error) {
	if !byHuman {
		return runbookforge.RunbookCandidate{}, ErrPromotionRequiresHumanConfirmation
	}
	candidate, err := s.store.GetCandidate(ctx, workspaceID, candidateID)
	if err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: promote get: %w", err)
	}
	if !candidate.ReadyForPromotion() {
		return runbookforge.RunbookCandidate{}, runbookforge.ErrCandidateNotReady
	}

	rb := runbook.Runbook{
		ID:          runbookIDFor(candidate),
		WorkspaceID: workspaceID,
		Title:       candidate.Title,
		Description: fmt.Sprintf("Auto-captured repeated ad-hoc op (reuse_count=%d). Review and parametrize the placeholders (<ADDR>, <N>, <STR>, <V>, <TOK>) before running.", candidate.ReuseCount),
		Type:        runbook.TypeWorkspaceReusable,
		Steps: []runbook.Step{{
			Description: "Captured ad-hoc operation (edit placeholders before running)",
			Command:     candidate.OpSkeleton,
			Target:      runbook.TargetLocal,
			Confirm:     true,
		}},
	}
	registered, err := s.registrar.Register(ctx, rb)
	if err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: promote register: %w", err)
	}
	if err := candidate.Promote(registered.ID); err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: promote transition: %w", err)
	}
	if err := s.store.SaveCandidate(ctx, candidate); err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: promote save: %w", err)
	}
	// Best-effort discovery index of the registered runbook (never fails the
	// promotion; the registered runbook is the source of truth).
	if s.indexer != nil {
		_ = s.indexer.Index(ctx, workspaceID, registered.ID, candidate.Title, candidate.OpSkeleton)
	}
	return candidate, nil
}

// Reject transitions candidateID from draft to rejected. No side-effects beyond
// the status change — a rejected candidate is excluded from future promotion.
func (s *PromotionService) Reject(ctx context.Context, workspaceID, candidateID string) (runbookforge.RunbookCandidate, error) {
	candidate, err := s.store.GetCandidate(ctx, workspaceID, candidateID)
	if err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: reject get: %w", err)
	}
	if err := candidate.Reject(); err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: reject transition: %w", err)
	}
	if err := s.store.SaveCandidate(ctx, candidate); err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge: reject save: %w", err)
	}
	return candidate, nil
}

// runbookIDFor derives a deterministic runbook id from the candidate's op
// signature, so re-promoting the same op updates the same runbook (Register is a
// versioned upsert) rather than spawning duplicates.
func runbookIDFor(c runbookforge.RunbookCandidate) string {
	hash := c.OpSignatureHash
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return "rb-adhoc-" + hash
}
