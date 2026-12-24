package agentregistry

import (
	"fmt"
	"regexp"
	"time"
)

// Clock supplies wall-clock time; injected so tests can use a fixed clock.
type Clock interface {
	Now() time.Time
}

// AgentProfileID is a lowercase-kebab identifier validated by profileIDRE.
type AgentProfileID string

var profileIDRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func (id AgentProfileID) Validate() error {
	if id == "" {
		return ErrEmptyID
	}
	if !profileIDRE.MatchString(string(id)) {
		return fmt.Errorf("agentregistry: profile ID %q must match ^[a-z][a-z0-9-]{0,63}$", id)
	}
	return nil
}

// AgentRole classifies the agent's function within the system.
type AgentRole string

const (
	RoleOrchestrator    AgentRole = "orchestrator"
	RoleSpecialist      AgentRole = "specialist"
	RoleReviewer        AgentRole = "reviewer"
	RoleTester          AgentRole = "tester"
	RoleDocumenter      AgentRole = "documenter"
	RoleSecurityAuditor AgentRole = "security_auditor"
	RoleArchitect       AgentRole = "architect"
	RoleDevOps          AgentRole = "devops"
)

var validRoles = map[AgentRole]struct{}{
	RoleOrchestrator: {}, RoleSpecialist: {}, RoleReviewer: {},
	RoleTester: {}, RoleDocumenter: {}, RoleSecurityAuditor: {},
	RoleArchitect: {}, RoleDevOps: {},
}

func (r AgentRole) Validate() error {
	if _, ok := validRoles[r]; !ok {
		return fmt.Errorf("agentregistry: unknown role %q", r)
	}
	return nil
}

// AgentStatus represents the operational state of a profile.
type AgentStatus string

const (
	StatusActive   AgentStatus = "active"
	StatusInactive AgentStatus = "inactive"
	StatusDraft    AgentStatus = "draft"
)

var validStatuses = map[AgentStatus]struct{}{
	StatusActive: {}, StatusInactive: {}, StatusDraft: {},
}

func (s AgentStatus) Validate() error {
	if _, ok := validStatuses[s]; !ok {
		return fmt.Errorf("%w: %q", ErrInvalidStatus, s)
	}
	return nil
}

const maxSystemPromptBytes = 10_000

// AgentProfile is the aggregate root for an agent's static configuration.
// All fields are value-typed; mutations return errors instead of panicking.
type AgentProfile struct {
	ID             AgentProfileID
	DisplayName    string
	Role           AgentRole
	SystemPrompt   string
	ModelPrimary   string
	ModelFallbacks []string
	Capabilities   []string // indexed via GIN in Postgres
	AllowedTools   []string // nil means unrestricted
	Status         AgentStatus
	BuiltIn        bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Validate checks all invariants without touching external systems.
func (p AgentProfile) Validate() error {
	if err := p.ID.Validate(); err != nil {
		return err
	}
	if err := p.Role.Validate(); err != nil {
		return err
	}
	if err := p.Status.Validate(); err != nil {
		return err
	}
	if len(p.SystemPrompt) > maxSystemPromptBytes {
		return ErrSystemPromptTooLong
	}
	return nil
}

// Activate transitions the profile to active status.
// Returns ErrBuiltInMutationDenied for built-in profiles.
func (p *AgentProfile) Activate(clock Clock) error {
	if p.BuiltIn {
		return ErrBuiltInMutationDenied
	}
	if p.Status == StatusActive {
		return ErrAlreadyActive
	}
	p.Status = StatusActive
	p.UpdatedAt = clock.Now()
	return nil
}

// Deactivate transitions the profile to inactive status.
// Returns ErrBuiltInMutationDenied for built-in profiles.
func (p *AgentProfile) Deactivate(clock Clock) error {
	if p.BuiltIn {
		return ErrBuiltInMutationDenied
	}
	if p.Status == StatusInactive {
		return ErrAlreadyInactive
	}
	p.Status = StatusInactive
	p.UpdatedAt = clock.Now()
	return nil
}
