package agentregistry

import "errors"

var (
	ErrProfileNotFound       = errors.New("agentregistry: profile not found")
	ErrProfileAlreadyExists  = errors.New("agentregistry: profile already exists")
	ErrBuiltInMutationDenied = errors.New("agentregistry: built-in profiles cannot be mutated")
	ErrAlreadyActive         = errors.New("agentregistry: profile is already active")
	ErrAlreadyInactive       = errors.New("agentregistry: profile is already inactive")
	ErrEmptyID               = errors.New("agentregistry: profile ID cannot be empty")
	ErrSystemPromptTooLong   = errors.New("agentregistry: system prompt exceeds 10 000 bytes")
	ErrInvalidStatus         = errors.New("agentregistry: invalid status")
	ErrAgentNotActive        = errors.New("agentregistry: agent is not active")
	// ErrConcurrentUpdate signals a lost-update race in UpdateAgent/
	// ActivateAgent/DeactivateAgent: another write changed the profile
	// between this call's read and its write (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS).
	ErrConcurrentUpdate = errors.New("agentregistry: profile was modified concurrently, retry with the latest version")

	ErrInvalidInstanceTransition = errors.New("agentregistry: invalid instance status transition")
	ErrInvalidHandoffTransition  = errors.New("agentregistry: invalid handoff status transition")
	ErrInstanceNotFound          = errors.New("agentregistry: instance not found")
	ErrHandoffNotFound           = errors.New("agentregistry: handoff not found")
)
