package icgapp

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// EntityHistory returns an entity's audit events newest-first, scoped to
// workspaceID (CD-ICG-WORKSPACE-ID-MANDATORY — an entity_id alone can
// collide across workspaces). Scoping happens in the EventStore query
// itself (before limit is applied), not by filtering the result after the
// fact — a post-fetch filter would silently under-return whenever the
// workspace's own history is thinner than the unscoped top-N. When since is
// non-zero, only events at/after it are kept. A nil EventStore yields an
// empty history (audit disabled), never an error.
func (s *Service) EntityHistory(ctx context.Context, workspaceID, entityID string, limit int, since time.Time) ([]icg.EntityEvent, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	if s.events == nil {
		return []icg.EntityEvent{}, nil
	}
	events, err := s.events.ListByEntity(ctx, workspaceID, entityID, limit)
	if err != nil {
		return nil, err
	}
	return filterSince(events, since), nil
}

// EdgeHistory returns an edge's audit events newest-first (see EntityHistory).
func (s *Service) EdgeHistory(ctx context.Context, workspaceID, edgeID string, limit int, since time.Time) ([]icg.EntityEvent, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	if s.events == nil {
		return []icg.EntityEvent{}, nil
	}
	events, err := s.events.ListByEdge(ctx, workspaceID, edgeID, limit)
	if err != nil {
		return nil, err
	}
	return filterSince(events, since), nil
}

// filterSince keeps events with OccurredAt >= since. A zero since is a no-op.
// Always returns a non-nil slice.
func filterSince(events []icg.EntityEvent, since time.Time) []icg.EntityEvent {
	if since.IsZero() {
		if events == nil {
			return []icg.EntityEvent{}
		}
		return events
	}
	out := make([]icg.EntityEvent, 0, len(events))
	for _, e := range events {
		if !e.OccurredAt.Before(since) {
			out = append(out, e)
		}
	}
	return out
}
