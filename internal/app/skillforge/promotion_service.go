package skillforgeapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

// ErrPromotionRequiresHumanConfirmation is returned when Promote is called
// without by_human=true explicit — mirrors kanban_epic-approve's confirmation
// gate. There is no default: a missing/false by_human ALWAYS fails Promote,
// even when every other precondition (ReuseCount, Status, slug) is satisfied.
var ErrPromotionRequiresHumanConfirmation = errors.New("skillforge: promotion requires explicit human confirmation (by_human=true)")

// ErrCommandAlreadyExists is returned when the derived slug already has a
// file at one of the live command paths — Promote never overwrites silently.
var ErrCommandAlreadyExists = errors.New("skillforge: a command file already exists at this slug's live path")

// PromotionService implements the human-gated SkillCandidate lifecycle:
// listing/reading candidates, and promoting/rejecting a candidate once
// ReuseCount>=2 confirms it as a genuinely repeated procedure.
//
// SECURITY (CD-SKILLFORGE-PROMOTION-MCP, triaged through 2 antithesis rounds):
//  1. Promote ALWAYS re-reads the candidate from Store (source of truth) and
//     validates ReuseCount>=2 && Status==Draft before writing anything to the
//     live command paths (.ukar/commands/global, .claude/commands) — a
//     fabricated staging file or discovery note carries no authority.
//  2. byHuman must be true, explicit, no default.
//  3. The derived slug is checked against BOTH live paths before writing: if
//     either already exists, Promote fails explicitly instead of overwriting
//     a command another candidate (or a human) already promoted.
//  4. Idempotent: promoting an already-Promoted candidate is rejected by the
//     Status==Draft precondition alone — no separate check needed.
//
// Promote is also the ONLY function in this package permitted to write to a
// live command path — statically enforced by
// TestPromotionGate_OnlyPromoteWritesLiveCommandPaths.
type PromotionService struct {
	store    skillforge.Store
	repoRoot string
}

// NewPromotionService wires a PromotionService backed by store. repoRoot is
// resolved once via resolveRepoRoot (REPO_ROOT env, falling back to cwd).
func NewPromotionService(store skillforge.Store) *PromotionService {
	return &PromotionService{store: store, repoRoot: resolveRepoRoot()}
}

// SetRepoRoot overrides the resolved repo root (see NewPromotionService) —
// primarily for tests, which must never let Promote's live-path writes land
// inside the real repo tree (resolveRepoRoot's cwd fallback resolves to the
// test binary's working directory, i.e. this package's source directory).
func (s *PromotionService) SetRepoRoot(root string) { s.repoRoot = root }

// List returns candidates filtered by status ("" = every status).
func (s *PromotionService) List(ctx context.Context, status skillforge.CandidateStatus) ([]skillforge.SkillCandidate, error) {
	candidates, err := s.store.ListCandidates(ctx, status)
	if err != nil {
		return nil, fmt.Errorf("skillforge: list: %w", err)
	}
	return candidates, nil
}

// Get returns a single candidate by ID.
func (s *PromotionService) Get(ctx context.Context, id string) (skillforge.SkillCandidate, error) {
	c, err := s.store.GetCandidate(ctx, id)
	if err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: get: %w", err)
	}
	return c, nil
}

// Promote writes candidateID's BodyTemplate to BOTH live command paths
// (.ukar/commands/global/<slug>.md and .claude/commands/<slug>.md) and marks
// the candidate Promoted — but only when every guardrail passes:
//  1. byHuman must be true.
//  2. The candidate, freshly reread from Store, must have ReuseCount>=2 and
//     Status==Draft (skillforge.SkillCandidate.ReadyForPromotion).
//  3. Neither live path may already exist for the derived slug.
func (s *PromotionService) Promote(ctx context.Context, candidateID string, byHuman bool) (skillforge.SkillCandidate, error) {
	if !byHuman {
		return skillforge.SkillCandidate{}, ErrPromotionRequiresHumanConfirmation
	}

	// Re-read from the Store — the source of truth. A staging file or
	// discovery note fabricated by hand carries no authority; only the
	// persisted row does.
	candidate, err := s.store.GetCandidate(ctx, candidateID)
	if err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: promote get: %w", err)
	}
	if !candidate.ReadyForPromotion() {
		return skillforge.SkillCandidate{}, skillforge.ErrCandidateNotReady
	}

	slug := Slugify(candidate.Title)
	globalPath := filepath.Join(s.repoRoot, ".ukar/commands/global", slug+".md")
	claudePath := filepath.Join(s.repoRoot, ".claude/commands", slug+".md")

	if pathExists(globalPath) {
		return skillforge.SkillCandidate{}, fmt.Errorf("%w: %s", ErrCommandAlreadyExists, globalPath)
	}
	if pathExists(claudePath) {
		return skillforge.SkillCandidate{}, fmt.Errorf("%w: %s", ErrCommandAlreadyExists, claudePath)
	}

	if err := writeFileEnsureDir(globalPath, candidate.BodyTemplate); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: promote write global: %w", err)
	}
	if err := writeFileEnsureDir(claudePath, candidate.BodyTemplate); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: promote write claude: %w", err)
	}

	if err := candidate.Promote(globalPath); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: promote transition: %w", err)
	}
	if err := s.store.SaveCandidate(ctx, candidate); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: promote save: %w", err)
	}
	return candidate, nil
}

// Reject transitions candidateID from draft to rejected. No filesystem
// side-effects — a rejected candidate is simply excluded from future
// promotion attempts.
func (s *PromotionService) Reject(ctx context.Context, candidateID string) (skillforge.SkillCandidate, error) {
	candidate, err := s.store.GetCandidate(ctx, candidateID)
	if err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: reject get: %w", err)
	}
	if err := candidate.Reject(); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: reject transition: %w", err)
	}
	if err := s.store.SaveCandidate(ctx, candidate); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge: reject save: %w", err)
	}
	return candidate, nil
}
