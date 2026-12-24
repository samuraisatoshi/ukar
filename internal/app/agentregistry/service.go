package agentregistry

import (
	"context"
	"errors"
	"fmt"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var (
	ErrProfileAlreadyExists = errors.New("agentregistry app: profile already exists")
	ErrBuiltInProfile       = errors.New("agentregistry app: built-in profiles cannot be mutated")
)

// ListAgentsFilter carries optional filters for ListAgents.
type ListAgentsFilter struct {
	Role       *domain.AgentRole
	Status     *domain.AgentStatus
	Capability *string
}

// AgentRegistryService orchestrates AgentProfile use cases.
// It depends only on domain ports — no infra imports.
type AgentRegistryService struct {
	profiles domain.AgentProfileRepo
	audit    domain.AuditRepo
	clock    domain.Clock
}

// NewAgentRegistryService constructs an AgentRegistryService.
func NewAgentRegistryService(profiles domain.AgentProfileRepo, audit domain.AuditRepo, clock domain.Clock) *AgentRegistryService {
	return &AgentRegistryService{profiles: profiles, audit: audit, clock: clock}
}

// RegisterAgent validates and persists a new AgentProfile.
// Returns ErrProfileAlreadyExists if an entry with the same ID exists.
//
// Uses SaveConditional with a zero time.Time as expectedUpdatedAt instead of
// an Exists-then-Save check: the zero value can never match a real row's
// updated_at, so the CAS only succeeds via the plain-insert branch (brand
// new ID) — closing the TOCTOU window an Exists check followed by a separate
// Save would otherwise leave open between two concurrent registrations of
// the same ID (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS review finding).
func (s *AgentRegistryService) RegisterAgent(ctx context.Context, p domain.AgentProfile) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("agentregistry app: validate: %w", err)
	}
	p.CreatedAt = s.clock.Now()
	p.UpdatedAt = s.clock.Now()
	ok, err := s.profiles.SaveConditional(ctx, p, time.Time{})
	if err != nil {
		return fmt.Errorf("agentregistry app: save: %w", err)
	}
	if !ok {
		return ErrProfileAlreadyExists
	}
	return s.appendAudit(ctx, "profile.registered", p.ID, "register")
}

// UpdateAgent applies a partial update on top of the existing profile. Returns
// ErrBuiltInProfile for built-in profiles. The caller only supplies the fields
// it wants to change — Status, BuiltIn, CreatedAt (never exposed by the update
// DTO) and every zero-value field (Role, DisplayName, SystemPrompt,
// ModelPrimary, ModelFallbacks, Capabilities, AllowedTools) are preserved from
// the persisted profile. To actually clear a slice/string field, callers must
// currently re-send every other field they want to keep (full replace of
// exposed fields is not distinguishable from "omitted").
func (s *AgentRegistryService) UpdateAgent(ctx context.Context, p domain.AgentProfile) error {
	existing, err := s.profiles.FindByID(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("agentregistry app: find: %w", err)
	}
	if existing.BuiltIn {
		return ErrBuiltInProfile
	}
	p.Status = existing.Status
	p.CreatedAt = existing.CreatedAt
	if p.Role == "" {
		p.Role = existing.Role
	}
	if p.DisplayName == "" {
		p.DisplayName = existing.DisplayName
	}
	if p.SystemPrompt == "" {
		p.SystemPrompt = existing.SystemPrompt
	}
	if p.ModelPrimary == "" {
		p.ModelPrimary = existing.ModelPrimary
	}
	if p.ModelFallbacks == nil {
		p.ModelFallbacks = existing.ModelFallbacks
	}
	if p.Capabilities == nil {
		p.Capabilities = existing.Capabilities
	}
	if p.AllowedTools == nil {
		p.AllowedTools = existing.AllowedTools
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("agentregistry app: validate: %w", err)
	}
	expectedUpdatedAt := existing.UpdatedAt
	p.UpdatedAt = s.clock.Now()
	ok, err := s.profiles.SaveConditional(ctx, p, expectedUpdatedAt)
	if err != nil {
		return fmt.Errorf("agentregistry app: save: %w", err)
	}
	if !ok {
		return domain.ErrConcurrentUpdate
	}
	return s.appendAudit(ctx, "profile.updated", p.ID, "update")
}

// ActivateAgent transitions a profile to active status, making it eligible
// for task.submit (which requires StatusActive). Returns ErrBuiltInProfile
// for built-in profiles.
func (s *AgentRegistryService) ActivateAgent(ctx context.Context, id domain.AgentProfileID) error {
	p, err := s.profiles.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("agentregistry app: find: %w", err)
	}
	if p.BuiltIn {
		return ErrBuiltInProfile
	}
	expectedUpdatedAt := p.UpdatedAt
	if err := p.Activate(s.clock); err != nil {
		return fmt.Errorf("agentregistry app: activate: %w", err)
	}
	ok, err := s.profiles.SaveConditional(ctx, p, expectedUpdatedAt)
	if err != nil {
		return fmt.Errorf("agentregistry app: save: %w", err)
	}
	if !ok {
		return domain.ErrConcurrentUpdate
	}
	return s.appendAudit(ctx, "profile.activated", id, "activate")
}

// DeactivateAgent transitions a profile to inactive status.
// Returns ErrBuiltInProfile for built-in profiles.
func (s *AgentRegistryService) DeactivateAgent(ctx context.Context, id domain.AgentProfileID) error {
	p, err := s.profiles.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("agentregistry app: find: %w", err)
	}
	if p.BuiltIn {
		return ErrBuiltInProfile
	}
	expectedUpdatedAt := p.UpdatedAt
	if err := p.Deactivate(s.clock); err != nil {
		return fmt.Errorf("agentregistry app: deactivate: %w", err)
	}
	ok, err := s.profiles.SaveConditional(ctx, p, expectedUpdatedAt)
	if err != nil {
		return fmt.Errorf("agentregistry app: save: %w", err)
	}
	if !ok {
		return domain.ErrConcurrentUpdate
	}
	return s.appendAudit(ctx, "profile.deactivated", id, "deactivate")
}

// GetAgentProfile returns a profile by ID.
func (s *AgentRegistryService) GetAgentProfile(ctx context.Context, id domain.AgentProfileID) (domain.AgentProfile, error) {
	p, err := s.profiles.FindByID(ctx, id)
	if err != nil {
		return domain.AgentProfile{}, fmt.Errorf("agentregistry app: find: %w", err)
	}
	return p, nil
}

// ListAgents returns profiles matching the filter. At most one filter field is used;
// Capability takes priority, then Status, then Role; no filter returns all.
func (s *AgentRegistryService) ListAgents(ctx context.Context, f ListAgentsFilter) ([]domain.AgentProfile, error) {
	switch {
	case f.Capability != nil:
		return s.profiles.FindByCapability(ctx, *f.Capability)
	case f.Status != nil:
		return s.profiles.FindByStatus(ctx, *f.Status)
	default:
		return s.profiles.FindAll(ctx)
	}
}

// BootstrapBuiltInProfiles upserts built-in profiles idempotently.
// The repo's ON CONFLICT guard ensures built_in flag is never overwritten.
func (s *AgentRegistryService) BootstrapBuiltInProfiles(ctx context.Context, profiles []domain.AgentProfile) error {
	for _, p := range profiles {
		p.BuiltIn = true
		if p.Status == "" {
			p.Status = domain.StatusActive
		}
		if p.CreatedAt.IsZero() {
			p.CreatedAt = s.clock.Now()
		}
		p.UpdatedAt = s.clock.Now()
		if err := p.Validate(); err != nil {
			return fmt.Errorf("agentregistry app: bootstrap %q: validate: %w", p.ID, err)
		}
		if err := s.profiles.Save(ctx, p); err != nil {
			return fmt.Errorf("agentregistry app: bootstrap %q: %w", p.ID, err)
		}
	}
	return nil
}

// appendAudit writes a single audit entry for a mutating operation.
func (s *AgentRegistryService) appendAudit(ctx context.Context, eventType string, agentID domain.AgentProfileID, action string) error {
	entry := domain.AuditEntry{
		EventType:  eventType,
		AgentID:    agentID,
		Payload:    map[string]string{"action": action},
		OccurredAt: s.clock.Now(),
	}
	if err := s.audit.Append(ctx, entry); err != nil {
		return fmt.Errorf("agentregistry app: audit %q: %w", eventType, err)
	}
	return nil
}
