package envregistry

import "context"

// Store is the durable backing for the environment registry, implemented by
// infra/postgres over the UNLOGGED agent_environments table — cheap writes that
// survive a normal ukar-core restart. A nil Store makes the Registry in-memory only
// (no durability across restart). Mirrors agentregistry.PresenceStore.
type Store interface {
	Upsert(ctx context.Context, rec EnvRecord) error
	Delete(ctx context.Context, envID string) error
	LoadAll(ctx context.Context) ([]EnvRecord, error)
}

// Recorder is the narrow write seam the provision boundaries (cardtask.dispatch,
// swarm, worktree.manage handlers) depend on, so they record a provision or release
// without importing the whole Registry. *Registry satisfies it. Guard nil at the
// call site (a nil Recorder means "registry disabled" — record nothing).
type Recorder interface {
	// Record upserts a provisioned environment into the registry.
	Record(rec EnvRecord)
	// Forget removes an environment (clean release / teardown). Idempotent.
	Forget(envID string)
}
