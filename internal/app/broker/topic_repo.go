package broker

import (
	"context"

	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// TopicRepo is the persistence port for Topic aggregates.
// Implementations must be safe for concurrent use.
type TopicRepo interface {
	// Save persists a new Topic. Returns an error if the id already exists.
	Save(ctx context.Context, t *domain.Topic) error
	// Get retrieves a Topic by id. Returns ErrTopicNotFound if absent.
	Get(ctx context.Context, id string) (*domain.Topic, error)
	// ListActive returns all active topics for workspaceID, ordered by created_at.
	ListActive(ctx context.Context, workspaceID string) ([]*domain.Topic, error)
	// UpdateStatus persists a topic status change (active/inactive).
	UpdateStatus(ctx context.Context, id string, status domain.TopicStatus) error
}
