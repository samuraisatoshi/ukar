package agentregistry

import (
	"context"
	"time"
)

// AgentProfileRepo defines persistence operations for AgentProfile aggregates.
type AgentProfileRepo interface {
	Save(ctx context.Context, p AgentProfile) error
	// SaveConditional upserts p only if no existing row exists (plain insert)
	// OR the existing row's UpdatedAt still matches expectedUpdatedAt (CAS
	// update) — used by the three read-existing-then-write flows
	// (UpdateAgent/ActivateAgent/DeactivateAgent) to guard against a
	// concurrent write silently overwriting a change made in between this
	// call's read and its write. Returns false (no error) when the CAS check
	// fails; the caller maps that to ErrConcurrentUpdate.
	SaveConditional(ctx context.Context, p AgentProfile, expectedUpdatedAt time.Time) (bool, error)
	FindByID(ctx context.Context, id AgentProfileID) (AgentProfile, error)
	FindByCapability(ctx context.Context, capability string) ([]AgentProfile, error)
	FindByStatus(ctx context.Context, s AgentStatus) ([]AgentProfile, error)
	FindAll(ctx context.Context) ([]AgentProfile, error)
	Delete(ctx context.Context, id AgentProfileID) error
	Exists(ctx context.Context, id AgentProfileID) (bool, error)
}

// TaskRepository defines persistence operations for AgentTask entities.
type TaskRepository interface {
	Save(ctx context.Context, t AgentTask) error
	FindByID(ctx context.Context, id TaskID) (AgentTask, error)
	ListByAgent(ctx context.Context, agentID AgentProfileID, status *TaskStatus) ([]AgentTask, error)
	Delete(ctx context.Context, id TaskID) error
}
