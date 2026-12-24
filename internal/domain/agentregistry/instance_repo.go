package agentregistry

import (
	"context"
	"time"
)

// AgentInstanceRepo defines persistence operations for AgentInstance aggregates.
type AgentInstanceRepo interface {
	Save(ctx context.Context, i AgentInstance) error
	FindByID(ctx context.Context, id InstanceID) (AgentInstance, error)
	FindByProfileID(ctx context.Context, profileID AgentProfileID) ([]AgentInstance, error)
	// FindLeastLoaded returns the healthy instance with the lowest current_load
	// that serves the given capability. Uses FOR UPDATE SKIP LOCKED to avoid
	// contention under concurrent schedulers.
	FindLeastLoaded(ctx context.Context, capability string) (AgentInstance, error)
	FindHealthy(ctx context.Context) ([]AgentInstance, error)
	Delete(ctx context.Context, id InstanceID) error
}

// HandoffRepo defines persistence operations for HandoffRequest aggregates.
type HandoffRepo interface {
	Save(ctx context.Context, h HandoffRequest) error
	FindByID(ctx context.Context, id HandoffID) (HandoffRequest, error)
	// FindPendingTimedOut returns pending or acknowledged handoffs whose
	// ack_deadline has passed before now.
	FindPendingTimedOut(ctx context.Context, now time.Time) ([]HandoffRequest, error)
	// MarkTimedOut atomically transitions id to timeout, but only if it is
	// still pending/acknowledged — a conditional UPDATE, not a full Save, so
	// a concurrent Ack/Complete between the sweep's SELECT and this call is
	// never clobbered. Returns true if the row was actually transitioned.
	MarkTimedOut(ctx context.Context, id HandoffID) (bool, error)
	FindByWorkItem(ctx context.Context, workItemID string) ([]HandoffRequest, error)
	FindByTargetInstance(ctx context.Context, instanceID InstanceID) ([]HandoffRequest, error)
}
