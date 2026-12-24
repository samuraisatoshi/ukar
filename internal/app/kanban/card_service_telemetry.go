package kbapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// CardCriteriaTelemetryResolver is the narrow port CardService needs to
// resolve skilltelemetry invocations tied to a card whose acceptance
// criterion was just met — satisfied by *skilltelemetryapp.TelemetryService
// (ResolveByCard).
type CardCriteriaTelemetryResolver interface {
	ResolveByCard(ctx context.Context, cardID string, outcome skilltelemetry.Outcome) error
}

// SetTelemetryResolver wires the skilltelemetry outcome-resolution hook
// (CD-SKILLTELEMETRY-DOMAIN-HOOK). nil is a deliberate incremental-rollout
// choice, not a bug: until this is wired (cmd/ukar-core, a later card),
// MeetCriterion behaves exactly as before — the criterion-tracking behavior
// and the telemetry hook are independently useful.
func (s *CardService) SetTelemetryResolver(tr CardCriteriaTelemetryResolver) {
	s.telemetryResolver = tr
}

// MeetCriterion marks the criterion at index as met. When a telemetry
// resolver is wired, any still-unknown skilltelemetry invocation associated
// with this card is resolved to success — there is no separate "violated"
// event in the kanban Card domain today (only Criterion.Met bool), so
// success is the only outcome this hook can ever produce.
func (s *CardService) MeetCriterion(ctx context.Context, id string, index int) error {
	if err := s.ports.Criteria.MeetCriterion(ctx, id, index); err != nil {
		return err
	}
	if s.telemetryResolver != nil {
		if err := s.telemetryResolver.ResolveByCard(ctx, id, skilltelemetry.OutcomeSuccess); err != nil {
			return fmt.Errorf("meet criterion: resolve telemetry: %w", err)
		}
	}
	return nil
}
