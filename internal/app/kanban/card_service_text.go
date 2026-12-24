package kbapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// The writes of card text. Under card policy v2 each one is checked against the limits of the card text before it is
// stored (CD-GROOMING-DET-WRITE-GUARD): the same limits and the same order texts as the shape check of
// grooming-validate. A refused write returns a *kanban.CardShapeError and stores nothing.

// WithCardPolicyV2 sets the check of the card policy. enabled is called only when a write breaks a limit, and it
// returns true only for a workspace on policy v2. With no check, which is the default, every text is accepted as
// before: the service is a v1 service.
func (s *CardService) WithCardPolicyV2(enabled func(context.Context) bool) *CardService {
	s.policyV2 = enabled
	return s
}

// v2On reports whether the guard is on for this call: a check is set and the workspace follows v2.
func (s *CardService) v2On(ctx context.Context) bool {
	return s.policyV2 != nil && s.policyV2(ctx)
}

// guardWrite refuses a write whose text breaks a limit. Only the text that the write changes is checked
// (kanban.WriteOrders), so a card that is already over a limit is not changed by the guard. The policy is read only
// when there is an order to give.
func (s *CardService) guardWrite(ctx context.Context, before, after kanban.Card) error {
	if s.policyV2 == nil {
		return nil
	}
	orders := kanban.WriteOrders(before, after)
	if len(orders) == 0 || !s.policyV2(ctx) {
		return nil
	}
	return &kanban.CardShapeError{Orders: orders}
}

// Create constructs and persists a new card in backlog. createdAt is taken from
// the injected clock so the domain stays time-free.
// When id is empty the repo's workspace sequence is used to generate it (CD-632).
func (s *CardService) Create(ctx context.Context, workspaceID, id, title, description string, priority kanban.Priority, criteria []kanban.Criterion) (kanban.Card, error) {
	// CD-GROOMING-DET-WRITE-GUARD: under card policy v2 a card with a text over a limit is refused before an id is generated,
	// so a refusal writes nothing and uses no number of the sequence.
	if err := s.guardWrite(ctx, kanban.Card{}, kanban.Card{Description: description, Criteria: criteria}); err != nil {
		return kanban.Card{}, err
	}
	if id == "" {
		generated, err := s.ports.Writer.GenerateCardID(ctx)
		if err != nil {
			return kanban.Card{}, fmt.Errorf("card.Create: generate id: %w", err)
		}
		id = generated
	} else if _, err := s.ports.Reader.GetCard(ctx, id); err == nil {
		return kanban.Card{}, kanban.ErrCardAlreadyExists
	} else if !errors.Is(err, kanban.ErrNotFound) {
		return kanban.Card{}, fmt.Errorf("card.Create: check existing id: %w", err)
	}
	c, err := kanban.NewCard(id, workspaceID, title, description, priority, s.clock.Now(), criteria)
	if err != nil {
		return kanban.Card{}, err
	}
	if err := s.ports.Writer.SaveCard(ctx, c); err != nil {
		return kanban.Card{}, err
	}
	s.emitCardOntology(ctx, c)
	return c, nil
}

// AddCriterion appends an acceptance criterion. Under card policy v2 the card after the write is checked first: a
// criterion over the limit, or a criterion over the count of 6, is refused and nothing is written
// (CD-GROOMING-DET-WRITE-GUARD). Under v1 the call is the same as before.
func (s *CardService) AddCriterion(ctx context.Context, id, description string) error {
	if s.v2On(ctx) {
		before, err := s.ports.Reader.GetCard(ctx, id)
		if err != nil {
			return err
		}
		after := before
		after.Criteria = append(append([]kanban.Criterion(nil), before.Criteria...), kanban.Criterion{Description: description})
		if err := s.guardWrite(ctx, before, after); err != nil {
			return err
		}
	}
	if err := s.ports.Criteria.AddCriterion(ctx, id, description); err != nil {
		return err
	}
	s.emitCriterionOntology(ctx, id, description)
	return nil
}

// Update applies a partial update to the card: only non-zero fields are written.
func (s *CardService) Update(ctx context.Context, id, title, description string, priority kanban.Priority) error {
	if err := s.mutateErr(ctx, id, func(c *kanban.Card) error {
		if title != "" {
			c.Title = title
		}
		if description != "" {
			c.Description = description
		}
		if priority != "" {
			if !priority.Valid() {
				return kanban.ErrInvalidPriority
			}
			c.Priority = priority
		}
		return nil
	}); err != nil {
		return err
	}
	s.emitCardOntologyByID(ctx, id)
	return nil
}
