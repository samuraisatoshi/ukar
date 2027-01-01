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

// FormalSpecPresenceChecker optionally reports whether at least one verification
// spec exists for a card (used to fail closed when a card requires TLA+).
type FormalSpecPresenceChecker interface {
	HasCardVerificationSpec(ctx context.Context, workspaceID, cardID string) (bool, error)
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
	if err != nil {
		return fmt.Errorf("%w: formal drift check failed: %v", kanban.ErrInvalidTransition, err)
	}
	if len(issues) > 0 {
		return fmt.Errorf("%w: formal drift gate blocked review->tested: %s", kanban.ErrInvalidTransition, strings.Join(issues, "; "))
	}
	if s.cardRequiresFormalSpec(ctx, c) {
		if checker, ok := s.ports.FormalDrift.(FormalSpecPresenceChecker); ok {
			hasSpec, herr := checker.HasCardVerificationSpec(ctx, s.workspace, c.ID)
			if herr != nil {
				return fmt.Errorf("%w: formal spec presence check failed: %v", kanban.ErrInvalidTransition, herr)
			}
			if !hasSpec {
				return fmt.Errorf("%w: formal drift gate blocked review->tested: card requires TLA+ verification spec", kanban.ErrInvalidTransition)
			}
		}
	}
	return nil
}

func (s *CardService) cardRequiresFormalSpec(ctx context.Context, c kanban.Card) bool {
	if c.Metadata != nil && strings.EqualFold(strings.TrimSpace(c.Metadata["tla_required"]), "true") {
		return true
	}
	if s.ports.Gates == nil {
		return false
	}
	gates, err := s.ports.Gates.ListGates(ctx, c.ID)
	if err != nil {
		return false
	}
	for _, g := range gates {
		if g.Name == "sdd-tla" {
			return true
		}
	}
	return false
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
