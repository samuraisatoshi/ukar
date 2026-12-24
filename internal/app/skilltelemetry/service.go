// Package skilltelemetryapp implements the skilltelemetry application use
// cases: recording a skill invocation and resolving its outcome, either
// directly (ResolveOutcome) or via the card/cardtask hooks (ResolveByCardTask,
// ResolveByCard).
//
// Layering rule (DIP): this package imports only internal/domain/skilltelemetry
// (and the stdlib/uuid). It MUST NOT import internal/infra — the Store and
// Clock ports are injected at the composition root.
package skilltelemetryapp

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// TelemetryService records skill invocations and resolves their outcome.
type TelemetryService struct {
	store skilltelemetry.Store
	clock skilltelemetry.Clock
}

// NewTelemetryService wires a TelemetryService.
func NewTelemetryService(store skilltelemetry.Store, clock skilltelemetry.Clock) *TelemetryService {
	return &TelemetryService{store: store, clock: clock}
}

// RecordInvocation persists a new invocation with Outcome=OutcomeUnknown.
// cardID/cardTaskID may be empty — an invocation with neither is legitimate
// and simply never gets resolved by the card/cardtask hooks.
func (s *TelemetryService) RecordInvocation(ctx context.Context, workspaceID, skillName, cardID, cardTaskID string) (skilltelemetry.Invocation, error) {
	if skillName == "" {
		return skilltelemetry.Invocation{}, fmt.Errorf("skilltelemetry: record invocation: skill_name required")
	}
	inv := skilltelemetry.Invocation{
		ID:          uuid.NewString(),
		WorkspaceID: workspaceID,
		SkillName:   skillName,
		CardID:      cardID,
		CardTaskID:  cardTaskID,
		InvokedAt:   s.clock.Now(),
		Outcome:     skilltelemetry.OutcomeUnknown,
	}
	if err := s.store.Save(ctx, inv); err != nil {
		return skilltelemetry.Invocation{}, fmt.Errorf("skilltelemetry: record invocation: %w", err)
	}
	return inv, nil
}

// ResolveOutcome settles a single invocation's Outcome directly by id.
// Called by hooks that already know the exact invocation (e.g. a future MCP
// report path); the card/cardtask hooks instead go through
// ResolveByCardTask/ResolveByCard because they only know the cardtask/card
// id, not individual invocation ids.
func (s *TelemetryService) ResolveOutcome(ctx context.Context, invocationID string, outcome skilltelemetry.Outcome) error {
	if !outcome.Valid() {
		return fmt.Errorf("skilltelemetry: resolve outcome: invalid outcome %q", outcome)
	}
	if _, err := s.store.Get(ctx, invocationID); err != nil {
		return fmt.Errorf("skilltelemetry: resolve outcome %s: %w", invocationID, err)
	}
	if err := s.store.UpdateOutcome(ctx, invocationID, outcome, s.clock.Now()); err != nil {
		return fmt.Errorf("skilltelemetry: resolve outcome %s: %w", invocationID, err)
	}
	return nil
}

// ResolveByCardTask resolves every still-unknown invocation associated with
// cardTaskID to outcome. More than one invocation may share a CardTaskID
// (e.g. a skill invoked multiple times while working the same cardtask) —
// all of them are resolved. cardTaskID=="" is a deliberate no-op (never an
// error): an invocation with no cardtask association must never resolve.
func (s *TelemetryService) ResolveByCardTask(ctx context.Context, cardTaskID string, outcome skilltelemetry.Outcome) error {
	if cardTaskID == "" {
		return nil
	}
	if !outcome.Valid() {
		return fmt.Errorf("skilltelemetry: resolve by cardtask %s: invalid outcome %q", cardTaskID, outcome)
	}
	invs, err := s.store.FindUnresolvedByCardTask(ctx, cardTaskID)
	if err != nil {
		return fmt.Errorf("skilltelemetry: resolve by cardtask %s: %w", cardTaskID, err)
	}
	now := s.clock.Now()
	for _, inv := range invs {
		if err := s.store.UpdateOutcome(ctx, inv.ID, outcome, now); err != nil {
			return fmt.Errorf("skilltelemetry: resolve by cardtask %s: invocation %s: %w", cardTaskID, inv.ID, err)
		}
	}
	return nil
}

// ResolveByCard resolves every still-unknown invocation associated with
// cardID to outcome. Symmetric to ResolveByCardTask; needed by the card
// acceptance-criteria hook (kanban.CardService.MeetCriterion), which only
// knows the card id, not a cardtask id. cardID=="" is a deliberate no-op.
func (s *TelemetryService) ResolveByCard(ctx context.Context, cardID string, outcome skilltelemetry.Outcome) error {
	if cardID == "" {
		return nil
	}
	if !outcome.Valid() {
		return fmt.Errorf("skilltelemetry: resolve by card %s: invalid outcome %q", cardID, outcome)
	}
	invs, err := s.store.FindUnresolvedByCard(ctx, cardID)
	if err != nil {
		return fmt.Errorf("skilltelemetry: resolve by card %s: %w", cardID, err)
	}
	now := s.clock.Now()
	for _, inv := range invs {
		if err := s.store.UpdateOutcome(ctx, inv.ID, outcome, now); err != nil {
			return fmt.Errorf("skilltelemetry: resolve by card %s: invocation %s: %w", cardID, inv.ID, err)
		}
	}
	return nil
}

// EfficacyReport aggregates invocation outcomes per skill for workspaceID
// within the half-open window [since, until). Backs the
// skilltelemetry_efficacy-report MCP tool (CD-SKILLTELEMETRY-MCP-REPORT).
// Pure pass-through to the store's aggregate query — no business logic to
// enforce here beyond what Store.EfficacyReport itself documents.
func (s *TelemetryService) EfficacyReport(ctx context.Context, workspaceID string, since, until time.Time) ([]skilltelemetry.SkillEfficacy, error) {
	report, err := s.store.EfficacyReport(ctx, workspaceID, since, until)
	if err != nil {
		return nil, fmt.Errorf("skilltelemetry: efficacy report: %w", err)
	}
	return report, nil
}
