// Package cardtask — IntegrateService (RF-17): marks all validated CardTasks
// for a card as integrated once every task has passed the validation gate.
package cardtask

import (
	"context"
	"fmt"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// IntegrateResult summarises the integration outcome.
type IntegrateResult struct {
	CardID       string                   `json:"card_id"`
	TaskCount    int                      `json:"task_count"`
	IntegratedAt time.Time                `json:"integrated_at"`
	Brief        *domain.IntegrationBrief `json:"brief,omitempty"`
}

// IntegrateService transitions all validated CardTasks for a card to integrated.
type IntegrateService struct {
	repo       domain.CardTaskRepository
	synthesize *SynthesizeService // optional — nil skips the pre-integrate synthesis pass
	clock      func() time.Time
}

// NewIntegrateService constructs the service.
func NewIntegrateService(repo domain.CardTaskRepository) *IntegrateService {
	return &IntegrateService{repo: repo, clock: time.Now}
}

// WithSynthesis enables a pre-integrate synthesis pass (RLM pattern): before
// transitioning tasks, Integrate condenses their ValidationReports into an
// IntegrationBrief and aborts with domain.ErrConflictsUnresolved when real
// conflicts are found. A synthesis failure never blocks Integrate (fail-open)
// — only an explicit, successfully-produced Conflicts list does.
func (s *IntegrateService) WithSynthesis(sv *SynthesizeService) *IntegrateService {
	s.synthesize = sv
	return s
}

// Integrate transitions every validated CardTask for cardID to integrated.
// Returns ErrNotAllValidated when any task is still in an earlier state, or
// ErrConflictsUnresolved when WithSynthesis is set and synthesis surfaces
// real conflicts.
func (s *IntegrateService) Integrate(ctx context.Context, cardID string) (IntegrateResult, error) {
	if cardID == "" {
		return IntegrateResult{}, fmt.Errorf("integrate: card_id required")
	}

	ok, err := s.repo.AllValidated(ctx, cardID)
	if err != nil {
		return IntegrateResult{}, fmt.Errorf("integrate: check validated: %w", err)
	}
	if !ok {
		return IntegrateResult{}, domain.ErrNotAllValidated
	}

	var brief *domain.IntegrationBrief
	if s.synthesize != nil {
		if b, synthErr := s.synthesize.Synthesize(ctx, cardID); synthErr == nil {
			if !b.ReadyToIntegrate {
				return IntegrateResult{}, fmt.Errorf("integrate: %d conflict(s) — review before integrating: %w", len(b.Conflicts), domain.ErrConflictsUnresolved)
			}
			brief = &b
		}
		// synthErr != nil: fail-open — proceed with a plain integrate.
	}

	tasks, err := s.repo.ListByCard(ctx, cardID)
	if err != nil {
		return IntegrateResult{}, fmt.Errorf("integrate: list tasks: %w", err)
	}

	now := s.clock()
	count := 0
	for i := range tasks {
		t := &tasks[i]
		if t.Status != domain.StatusValidated {
			continue
		}
		if err := t.Transition(domain.StatusIntegrated); err != nil {
			return IntegrateResult{}, fmt.Errorf("integrate: transition %s: %w", t.ID, err)
		}
		if err := s.repo.Update(ctx, *t); err != nil {
			return IntegrateResult{}, fmt.Errorf("integrate: update %s: %w", t.ID, err)
		}
		count++
	}

	return IntegrateResult{CardID: cardID, TaskCount: count, IntegratedAt: now, Brief: brief}, nil
}
