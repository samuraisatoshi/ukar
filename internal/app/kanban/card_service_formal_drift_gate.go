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
	if c.Metadata != nil {
		if isValidFormalDriftWaiver(c.Metadata["formal_drift_waived"], c.Agent) {
			return nil
		}
	}
	issues, err := s.ports.FormalDrift.CheckCardFormalDrift(ctx, s.workspace, c.ID)
	if err != nil || len(issues) == 0 {
		return nil // fail-open on infrastructure error
	}
	return fmt.Errorf("%w: formal drift gate blocked review->tested: %s", kanban.ErrInvalidTransition, strings.Join(issues, "; "))
}

func isValidFormalDriftWaiver(raw, author string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	actor, reason, ok := strings.Cut(raw, ":")
	if !ok {
		return false
	}
	actor = strings.TrimSpace(actor)
	reason = strings.TrimSpace(reason)
	if actor == "" || reason == "" {
		return false
	}
	if strings.TrimSpace(author) != "" && strings.EqualFold(actor, strings.TrimSpace(author)) {
		return false
	}
	return true
}
