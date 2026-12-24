package agentregistry

import "time"

// AuditEntry is an append-only record of an action performed on an agent profile.
// No setters — values are set at construction and never modified.
type AuditEntry struct {
	ID          string
	EventType   string
	AgentID     AgentProfileID
	InstanceID  string // optional; empty when event is profile-level
	HandoffID   string // optional
	Payload     map[string]string
	OccurredAt  time.Time
}
