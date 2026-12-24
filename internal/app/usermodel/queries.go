package usermodel

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// List returns every active (non-superseded) Observation for (workspaceID,
// topic) — the current-state view. See History for the full audit trail.
func (s *UserModelService) List(ctx context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	if topic == "" {
		return nil, usermodel.ErrTopicRequired
	}
	return s.store.ListActive(ctx, workspaceID, topic)
}

// History returns every Observation ever recorded for (workspaceID, topic),
// active and superseded alike, oldest first — the full audit trail. See List
// for the current-state view.
func (s *UserModelService) History(ctx context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	if topic == "" {
		return nil, usermodel.ErrTopicRequired
	}
	return s.store.ListHistory(ctx, workspaceID, topic)
}
