package kbapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ErrOntologyGateBlocked is returned when moving a card to review or done while
// declared critical business rules or invariants remain planned, drifted, or unverified.
var ErrOntologyGateBlocked = errors.New("kanban: ontology completeness gate blocked")

func (s *CardService) checkOntologyCompletenessGate(ctx context.Context, c kanban.Card) error {
	if s.ports.OntologyGate == nil {
		return nil
	}
	missing, err := s.ports.OntologyGate.CheckCardCompleteness(ctx, s.workspace, c)
	if err != nil || len(missing) == 0 {
		return nil // fail-open on infrastructure error; block only on explicit rule violations
	}
	return fmt.Errorf("%w: %s", ErrOntologyGateBlocked, strings.Join(missing, "; "))
}

func (s *CardService) clearCardOntologyDrift(ctx context.Context, c kanban.Card) {
	if s.ports.OntologyGate == nil {
		return
	}
	if c.Metadata != nil {
		if j := strings.TrimSpace(c.Metadata["judge_verified_by"]); j != "" && strings.EqualFold(j, strings.TrimSpace(c.Agent)) {
			return
		}
	}
	if s.ports.VerdictChecker != nil {
		ok, err := s.ports.VerdictChecker.HasIndependentVerdict(ctx, s.workspace, c.ID, c.Agent)
		if err != nil || !ok {
			return
		}
	}
	_, _ = s.ports.OntologyGate.ClearCardDrift(ctx, s.workspace, c)
}
