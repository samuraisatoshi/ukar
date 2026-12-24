package context

import "context"

// SearchOpts carries optional filters for context search queries.
type SearchOpts struct {
	NoteType *NoteType
	Tags     []string
}

// SessionRepository defines persistence operations for Session aggregates.
type SessionRepository interface {
	FindByID(ctx context.Context, id string) (Session, error)
	FindActive(ctx context.Context, workspaceID string) (*Session, error)
	List(ctx context.Context, workspaceID string) ([]Session, error)
	Save(ctx context.Context, s Session) error
	Delete(ctx context.Context, id string) error
}

// CheckpointRepository defines persistence operations for Checkpoint entities.
type CheckpointRepository interface {
	NextSequence(ctx context.Context, sessionID string) (int, error)
	Save(ctx context.Context, cp Checkpoint) error
	ListBySession(ctx context.Context, sessionID string) ([]Checkpoint, error)
}

// NoteRepository defines persistence operations for Note entities.
type NoteRepository interface {
	Save(ctx context.Context, n Note) error
	Search(ctx context.Context, workspaceID, query string, opts SearchOpts) ([]Note, error)
}

// TodoRepository defines persistence operations for Todo entities.
type TodoRepository interface {
	Save(ctx context.Context, t Todo) error
	List(ctx context.Context, workspaceID string, status *TodoStatus) ([]Todo, error)
	Complete(ctx context.Context, id string) error
}

// FailedAttemptFilter carries optional filters for failed-attempt queries.
type FailedAttemptFilter struct {
	SessionID string
	CardID    string
	TaskID    string
	Limit     int
}

// FailedAttemptRepository defines persistence operations for FailedAttempt records.
type FailedAttemptRepository interface {
	Save(ctx context.Context, a FailedAttempt) error
	CountByFingerprint(ctx context.Context, workspaceID, cardID, sessionID, fingerprint string) (int, error)
	ListRecent(ctx context.Context, workspaceID string, filter FailedAttemptFilter) ([]FailedAttempt, error)
}
