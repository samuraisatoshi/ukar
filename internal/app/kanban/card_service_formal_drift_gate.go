package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// FormalDriftChecker checks whether a card has stale verification specs or uncaught
// negative mutation gaps before transitioning review -> tested (CD-SWARM-14).
type FormalDriftChecker interface {
	CheckCardFormalDrift(ctx context.Context, workspaceID, cardID string) ([]string, error)
}

func (s *CardService) checkFormalDriftGate(ctx context.Context, c kanban.Card) error {
	if s.ports.FormalDrift == nil {
		return nil
	}
	if c.Metadata != nil && strings.TrimSpace(c.Metadata["formal_drift_waived"]) != "" {
		return nil
	}
	issues, err := s.ports.FormalDrift.CheckCardFormalDrift(ctx, s.workspace, c.ID)
	if err != nil || len(issues) == 0 {
		return nil // fail-open on infrastructure error
	}
	return fmt.Errorf("%w: formal drift gate blocked review->tested: %s", kanban.ErrInvalidTransition, strings.Join(issues, "; "))
}
