package memory

import (
	"context"
	"time"
)

type SearchEpisode struct {
	ID          string
	WorkspaceID string
	SessionID   string
	CardID      string
	AgentName   string
	Namespace   string
	Query       string
	HitCount    int
	TopScore    float32
	ResultsJSON []byte
	CreatedAt   time.Time
}

type SearchEpisodeWriter interface {
	Save(ctx context.Context, e *SearchEpisode) error
}

type SearchEpisodeReader interface {
	ListByQuery(ctx context.Context, workspaceID, query string, limit int) ([]*SearchEpisode, error)
}
