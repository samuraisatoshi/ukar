package usermodel

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/app/usermodel/judge"
	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// Reconcile picks a single winning Observation among every active
// (non-superseded) observation sharing (workspaceID, topic), and marks every
// other one Superseded=true with SupersedesID set to the winner's ID.
//
// It runs entirely inside store.WithTopicLock so two concurrent Reconcile
// calls for the same (workspaceID, topic) partition serialize instead of
// racing to two different winners. It always reads the FULL set of active
// observations for the partition — never just the pair that triggered the
// call — and always picks exactly one winner from that set via
// judge.Synthesize, so a topic's "currently winning" observation can never
// fork into two independent winners. workspaceID == "" (global) and any
// specific workspaceID are disjoint partitions and are never compared
// against each other; that isolation is enforced by store.ListActive/
// WithTopicLock, which are always called with the same (workspaceID, topic)
// pair.
//
// With zero active observations it returns usermodel.ErrNoObservations. With
// exactly one, it is a no-op (nothing to reconcile) and that observation is
// returned as the winner. With two or more, judge.Synthesize decides.
func (s *UserModelService) Reconcile(ctx context.Context, workspaceID, topic string) (usermodel.Observation, error) {
	if topic == "" {
		return usermodel.Observation{}, usermodel.ErrTopicRequired
	}

	var winner usermodel.Observation
	err := s.store.WithTopicLock(ctx, workspaceID, topic, func(ctx context.Context, tx usermodel.Store) error {
		active, err := tx.ListActive(ctx, workspaceID, topic)
		if err != nil {
			return fmt.Errorf("usermodel: list active observations: %w", err)
		}
		if len(active) == 0 {
			return usermodel.ErrNoObservations
		}
		if len(active) == 1 {
			winner = active[0]
			return nil
		}
		if s.llm == nil {
			return fmt.Errorf("usermodel: reconcile needs %d>1 observations judged but no LocalInference is configured", len(active))
		}

		idx, _, err := judge.Synthesize(ctx, s.llm, active)
		if err != nil {
			return fmt.Errorf("usermodel: synthesize winner: %w", err)
		}
		if idx < 0 || idx >= len(active) {
			return fmt.Errorf("usermodel: judge returned out-of-range winner index %d for %d observations", idx, len(active))
		}
		winner = active[idx]

		for i, o := range active {
			if i == idx {
				continue
			}
			if err := tx.Supersede(ctx, o.ID, winner.ID); err != nil {
				return fmt.Errorf("usermodel: supersede %s: %w", o.ID, err)
			}
		}
		return nil
	})
	if err != nil {
		return usermodel.Observation{}, err
	}
	return winner, nil
}
