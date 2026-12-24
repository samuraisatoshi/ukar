package workspacehealth

import "context"

// CircuitBreakerRepo persists circuit-breaker state per workspace.
type CircuitBreakerRepo interface {
	// GetAll returns all persisted circuit breakers (for a bulk reset job).
	GetAll(ctx context.Context) ([]*CircuitBreaker, error)

	// Get retrieves the circuit breaker for a workspace, or returns a new
	// default breaker (not persisted) when none exists.
	Get(ctx context.Context, workspaceID string) (*CircuitBreaker, error)

	// Save upserts the circuit breaker state.
	Save(ctx context.Context, cb *CircuitBreaker) error
}

// DegradationWriter appends immutable DegradationEvent records.
type DegradationWriter interface {
	Append(ctx context.Context, event DegradationEvent) error
}

// DegradationReader reads the append-only degradation history.
type DegradationReader interface {
	// ListRecent returns up to limit events for workspaceID ordered by
	// occurred_at DESC. limit ≤ 0 defaults to 100.
	ListRecent(ctx context.Context, workspaceID string, limit int) ([]DegradationEvent, error)
}

// DependencyGraphReader provides read access to the workspace dependency graph.
type DependencyGraphReader interface {
	// LoadGraph returns the full dependency graph for all workspaces.
	// Returns an empty graph (not an error) when no edges exist.
	LoadGraph(ctx context.Context) (*DependencyGraph, error)

	// GetNode retrieves the WorkspaceNode identified by workspaceID.
	// Returns ErrWorkspaceNotFound when absent.
	GetNode(ctx context.Context, workspaceID string) (WorkspaceNode, error)
}

// DependencyGraphWriter manages persistence mutations for the dependency graph.
type DependencyGraphWriter interface {
	// UpsertNode inserts or updates a workspace node.
	UpsertNode(ctx context.Context, n WorkspaceNode) error

	// AddEdge persists a directed dependency edge (from → to).
	// The caller is responsible for cycle-checking before calling this method.
	AddEdge(ctx context.Context, from, to string) error

	// RemoveEdge deletes the dependency edge (from → to). Idempotent.
	RemoveEdge(ctx context.Context, from, to string) error
}
