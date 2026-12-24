package cardtask

import "context"

// CardTaskRepository defines the persistence port for the cardtask bounded
// context. The application layer depends on this interface; the infra layer
// supplies the Postgres implementation (CD-329).
//
// All methods propagate context cancellation and return ErrNotFound when the
// requested entity does not exist.
type CardTaskRepository interface {
	// Save persists a new CardTask. It returns an error if a task with the
	// same ID already exists.
	Save(ctx context.Context, t CardTask) error

	// Update persists mutations to an existing CardTask (status, worktree
	// path, validation report, timestamps).
	Update(ctx context.Context, t CardTask) error

	// Get retrieves a CardTask by its ID. Returns ErrNotFound when absent.
	Get(ctx context.Context, taskID string) (CardTask, error)

	// ListByCard returns all CardTasks whose CardID matches cardID, ordered
	// by creation time ascending. Returns an empty slice (not ErrNotFound)
	// when no tasks exist for the card.
	ListByCard(ctx context.Context, cardID string) ([]CardTask, error)

	// ListByStatus returns every CardTask in the workspace currently in the
	// given status, ordered by creation time ascending. Returns an empty
	// slice (not ErrNotFound) when none match (CD-KANBAN-NEXT-WORK: the
	// next-work frontier query scans the workspace-wide ready set, not one
	// card's tasks).
	ListByStatus(ctx context.Context, status TaskStatus) ([]CardTask, error)

	// Delete removes a CardTask by ID. It is a no-op when the task does not
	// exist (idempotent).
	Delete(ctx context.Context, taskID string) error

	// AllValidated reports whether every CardTask for cardID has reached
	// StatusValidated or StatusIntegrated. Returns false when the card has no
	// tasks or any task is in an earlier state.
	AllValidated(ctx context.Context, cardID string) (bool, error)
}
