package contextownership

import "fmt"

// OwnershipRecord is the state of a claimed bounded context.
type OwnershipRecord struct {
	WorkspaceID string  `json:"workspace_id"`
	ContextID   string  `json:"context_id"`
	AgentName   string  `json:"agent_name"`
	ClaimedAt   string  `json:"claimed_at"`
	CardID      *string `json:"card_id"`
}

// ClaimRequest holds inputs for a claim operation.
type ClaimRequest struct {
	WorkspaceID string
	ContextID   string
	AgentName   string
	CardID      *string
	Force       bool
}

// OwnershipConflictError is returned when a context is already claimed by another agent.
type OwnershipConflictError struct {
	ContextID    string
	CurrentOwner string
}

func (e *OwnershipConflictError) Error() string {
	return fmt.Sprintf("context %s already claimed by %s", e.ContextID, e.CurrentOwner)
}
