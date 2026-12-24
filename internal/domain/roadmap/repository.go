package roadmap

import (
	"context"
	"errors"
)

// ErrNotFound is returned by ReleaseRepository and RoadmapItemRepository when
// a requested entity does not exist.
var ErrNotFound = errors.New("roadmap: not found")

// ReleaseRepository is the persistence contract for Release aggregates.
type ReleaseRepository interface {
	Save(ctx context.Context, r Release) error
	FindByID(ctx context.Context, id string) (Release, error)
	List(ctx context.Context, workspaceID string) ([]Release, error)
	Delete(ctx context.Context, id string) error
}

// RoadmapItemRepository is the persistence contract for RoadmapItem aggregates.
type RoadmapItemRepository interface {
	Save(ctx context.Context, item RoadmapItem) error
	FindByID(ctx context.Context, id string) (RoadmapItem, error)
	ListByRelease(ctx context.Context, releaseID string) ([]RoadmapItem, error)
	Delete(ctx context.Context, id string) error
}
