package agentregistry

import "context"

// AuditRepo defines append-only persistence for AuditEntry records.
// Update and Delete are intentionally absent — the audit log is immutable.
type AuditRepo interface {
	Append(ctx context.Context, e AuditEntry) error
	ListByAgent(ctx context.Context, agentID AgentProfileID, limit int) ([]AuditEntry, error)
	ListByEvent(ctx context.Context, eventType string, limit int) ([]AuditEntry, error)
}
