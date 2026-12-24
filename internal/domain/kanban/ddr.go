package kanban

import (
	"context"
	"time"
)

// DDR is a Design Decision Record — a first-class domain entity that captures
// architectural decisions, rejected alternatives, and the rationale behind them.
type DDR struct {
	ID                   string
	WorkspaceID          string
	Title                string
	Decision             string
	AlternativesRejected []string
	Rationale            string
	Confidence           float64 // 0.0–1.0
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// DDRRepo is the persistence port for DDR entities.
type DDRRepo interface {
	Save(ctx context.Context, d DDR) error
	Get(ctx context.Context, id, workspaceID string) (DDR, error)
	List(ctx context.Context, workspaceID string) ([]DDR, error)
}
