package icg

import (
	"context"
	"encoding/json"
	"time"
)

// EventOp is the kind of mutation recorded in the ICG audit trail.
type EventOp string

const (
	EventCreated EventOp = "created"
	EventUpdated EventOp = "updated"
	EventDeleted EventOp = "deleted"
)

// EntityEvent is an immutable audit record of a mutation to an ICG entity or
// edge. Exactly one of EntityID/EdgeID is set. Before is empty for creations,
// After is empty for deletions. Actor is the A2A session id that caused it.
type EntityEvent struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspace_id,omitempty"`
	EntityID    string          `json:"entity_id,omitempty"`
	EdgeID      string          `json:"edge_id,omitempty"`
	Op          EventOp         `json:"op"`
	Before      json.RawMessage `json:"before,omitempty"`
	After       json.RawMessage `json:"after,omitempty"`
	Actor       string          `json:"actor"`
	// Reason is the caller's stated why for a deliberate correction; empty for
	// ordinary writes (migration 0151).
	Reason     string    `json:"reason,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

// EventStore is the domain port for the append-only ICG audit trail (EP-113).
type EventStore interface {
	// AppendEvent persists an event and returns it with the generated ID and
	// occurred_at populated.
	AppendEvent(ctx context.Context, e EntityEvent) (EntityEvent, error)
	// ListByEntity returns events for an entity within workspaceID, newest
	// first (limit<=0 -> default). Scoped in the query itself, not filtered
	// after the fact, so limit still caps the right workspace's events.
	ListByEntity(ctx context.Context, workspaceID, entityID string, limit int) ([]EntityEvent, error)
	// ListByEdge returns events for an edge within workspaceID, newest first
	// (limit<=0 -> default).
	ListByEdge(ctx context.Context, workspaceID, edgeID string, limit int) ([]EntityEvent, error)
}
