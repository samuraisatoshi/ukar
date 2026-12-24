package agentcontext

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when no profile exists for the given ID. Callers in
// this bounded context generally treat it as "empty section", not a hard
// error — see app.ProfileService.Resolve.
var ErrNotFound = errors.New("agentcontext: not found")

// ProfileRepository persists Epic/Card agent profiles, scoped to a workspace
// by the concrete adapter (mirrors every other repo in this codebase).
type ProfileRepository interface {
	// GetEpicProfile returns the epic's profile or ErrNotFound.
	GetEpicProfile(ctx context.Context, epicID string) (EpicAgentProfile, error)
	// UpsertEpicProfile creates or overwrites the epic's profile.
	UpsertEpicProfile(ctx context.Context, p EpicAgentProfile) error
	// GetCardProfile returns the card's profile or ErrNotFound.
	GetCardProfile(ctx context.Context, cardID string) (CardAgentProfile, error)
	// UpsertCardProfile creates or overwrites the card's profile.
	UpsertCardProfile(ctx context.Context, p CardAgentProfile) error
}

// ArtifactRepository persists ArtifactRecords, scoped to a workspace by the
// concrete adapter.
type ArtifactRepository interface {
	// RecordArtifacts idempotently records filePaths for cardID/epicID —
	// re-recording an already-known (cardID, filePath) pair is a no-op.
	RecordArtifacts(ctx context.Context, cardID, epicID string, filePaths []string, recordedAt time.Time) error
	// ListByCard returns every file path recorded for cardID.
	ListByCard(ctx context.Context, cardID string) ([]string, error)
	// ListByEpic returns every file path recorded for any card under epicID.
	ListByEpic(ctx context.Context, epicID string) ([]string, error)
}
