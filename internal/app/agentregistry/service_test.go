package agentregistry_test

import (
	"context"
	"errors"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// ── tests ─────────────────────────────────────────────────────────────────────

func TestRegisterAgent_OK(t *testing.T) {
	svc, profiles, audit := newService()
	ctx := context.Background()

	p := validProfile("my-agent")
	if err := svc.RegisterAgent(ctx, p); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}
	if _, err := profiles.FindByID(ctx, p.ID); err != nil {
		t.Error("profile not persisted")
	}
	if len(audit.entries) != 1 || audit.entries[0].EventType != "profile.registered" {
		t.Errorf("expected 1 audit entry 'profile.registered', got %v", audit.entries)
	}
}

func TestRegisterAgent_Duplicate(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()

	p := validProfile("dup-agent")
	_ = svc.RegisterAgent(ctx, p)
	err := svc.RegisterAgent(ctx, p)
	if !errors.Is(err, appregistry.ErrProfileAlreadyExists) {
		t.Fatalf("expected ErrProfileAlreadyExists, got %v", err)
	}
}

func TestUpdateAgent_BuiltIn(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("release-manager")
	p.BuiltIn = true
	profiles.store[p.ID] = p

	err := svc.UpdateAgent(ctx, p)
	if !errors.Is(err, appregistry.ErrBuiltInProfile) {
		t.Fatalf("expected ErrBuiltInProfile, got %v", err)
	}
}

func TestActivateAgent_BuiltIn(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("built-in-activate")
	p.BuiltIn = true
	profiles.store[p.ID] = p

	err := svc.ActivateAgent(ctx, p.ID)
	if !errors.Is(err, appregistry.ErrBuiltInProfile) {
		t.Fatalf("expected ErrBuiltInProfile, got %v", err)
	}
}

func TestActivateAgent_NotFound(t *testing.T) {
	svc, _, _ := newService()
	err := svc.ActivateAgent(context.Background(), "nope")
	if !errors.Is(err, domain.ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound, got %v", err)
	}
}

func TestActivateAgent_DraftToActive_AuditsEntry(t *testing.T) {
	svc, profiles, audit := newService()
	ctx := context.Background()

	p := validProfile("draft-to-active")
	profiles.store[p.ID] = p

	if err := svc.ActivateAgent(ctx, p.ID); err != nil {
		t.Fatalf("ActivateAgent: %v", err)
	}
	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.Status != domain.StatusActive {
		t.Errorf("expected status active, got %q", stored.Status)
	}
	if len(audit.entries) != 1 || audit.entries[0].EventType != "profile.activated" {
		t.Errorf("expected 1 audit entry 'profile.activated', got %v", audit.entries)
	}
}

func TestDeactivateAgent_BuiltIn(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("built-in-agent")
	p.BuiltIn = true
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p

	err := svc.DeactivateAgent(ctx, p.ID)
	if !errors.Is(err, appregistry.ErrBuiltInProfile) {
		t.Fatalf("expected ErrBuiltInProfile, got %v", err)
	}
	// Status must remain unchanged.
	stored := profiles.store[p.ID]
	if stored.Status != domain.StatusActive {
		t.Errorf("status changed unexpectedly to %q", stored.Status)
	}
}

func TestDeactivateAgent_AuditsEntry(t *testing.T) {
	svc, profiles, audit := newService()
	ctx := context.Background()

	p := validProfile("active-agent")
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p

	if err := svc.DeactivateAgent(ctx, p.ID); err != nil {
		t.Fatalf("DeactivateAgent: %v", err)
	}
	if len(audit.entries) != 1 || audit.entries[0].EventType != "profile.deactivated" {
		t.Errorf("expected 1 audit entry 'profile.deactivated', got %v", audit.entries)
	}
}

func TestBootstrapBuiltInProfiles_Idempotent(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	builtIns := []domain.AgentProfile{
		{ID: "orchestrator", Role: domain.RoleOrchestrator, Status: domain.StatusActive, BuiltIn: true},
	}

	if err := svc.BootstrapBuiltInProfiles(ctx, builtIns); err != nil {
		t.Fatalf("first bootstrap: %v", err)
	}
	if err := svc.BootstrapBuiltInProfiles(ctx, builtIns); err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}

	all, _ := profiles.FindAll(ctx)
	if len(all) != 1 {
		t.Errorf("expected 1 profile after 2 bootstraps, got %d", len(all))
	}
}

func TestListAgents_CapabilityDispatch(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("cap-agent")
	p.Capabilities = []string{"code-review"}
	profiles.store[p.ID] = p

	cap := "code-review"
	results, err := svc.ListAgents(ctx, appregistry.ListAgentsFilter{Capability: &cap})
	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	if len(results) == 0 {
		t.Error("expected at least one result")
	}
	if len(profiles.findByCapCalls) == 0 || profiles.findByCapCalls[0] != "code-review" {
		t.Errorf("FindByCapability not called with 'code-review': %v", profiles.findByCapCalls)
	}
}

func TestMutatingOps_EachAuditsOne(t *testing.T) {
	svc, profiles, audit := newService()
	ctx := context.Background()

	p := validProfile("audit-target")
	p.Status = domain.StatusActive
	_ = svc.RegisterAgent(ctx, p)

	// UpdateAgent
	_ = svc.UpdateAgent(ctx, p)

	// DeactivateAgent
	_ = svc.DeactivateAgent(ctx, p.ID)

	_ = profiles // used via svc

	// 3 mutating operations → 3 audit entries
	if len(audit.entries) != 3 {
		t.Errorf("expected 3 audit entries, got %d: %v", len(audit.entries), audit.entries)
	}
	types := []string{"profile.registered", "profile.updated", "profile.deactivated"}
	for i, want := range types {
		if audit.entries[i].EventType != want {
			t.Errorf("entry[%d]: want %q got %q", i, want, audit.entries[i].EventType)
		}
	}
}

func TestUpdateAgent_PartialUpdate_PreservesFieldsNotInDTO(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("partial-agent")
	p.Status = domain.StatusActive
	p.BuiltIn = false
	p.CreatedAt = testClock.Now().AddDate(0, 0, -30)
	profiles.store[p.ID] = p

	// Caller only supplies id + systemPrompt — Role/Status are zero-value,
	// mirroring exactly what the agent_update MCP tool sends when the
	// request omits fields not being changed.
	partial := domain.AgentProfile{
		ID:           p.ID,
		SystemPrompt: "updated prompt",
	}
	if err := svc.UpdateAgent(ctx, partial); err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.Status != domain.StatusActive {
		t.Errorf("expected Status preserved as active, got %q", stored.Status)
	}
	if stored.Role != domain.RoleSpecialist {
		t.Errorf("expected Role preserved as specialist, got %q", stored.Role)
	}
	if !stored.CreatedAt.Equal(p.CreatedAt) {
		t.Errorf("expected CreatedAt preserved, got %v", stored.CreatedAt)
	}
	if stored.SystemPrompt != "updated prompt" {
		t.Errorf("expected SystemPrompt updated, got %q", stored.SystemPrompt)
	}
}

func TestUpdateAgent_EmptyRoleInRequest_PreservesExistingRole(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("role-preserve-agent")
	p.Role = domain.RoleArchitect
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p

	err := svc.UpdateAgent(ctx, domain.AgentProfile{ID: p.ID, SystemPrompt: "x"})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.Role != domain.RoleArchitect {
		t.Errorf("expected Role preserved as architect, got %q", stored.Role)
	}
}

func TestUpdateAgent_PreservesCapabilitiesAllowedToolsDisplayNameModel(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("preserve-lists-agent")
	p.DisplayName = "Preserve Lists Agent"
	p.ModelPrimary = "claude-sonnet-4-6"
	p.Capabilities = []string{"cap-a", "cap-b"}
	p.AllowedTools = []string{"tool_*"}
	profiles.store[p.ID] = p

	// Only systemPrompt supplied — exactly what agent_update sends when the
	// caller wants to change just the prompt.
	err := svc.UpdateAgent(ctx, domain.AgentProfile{ID: p.ID, SystemPrompt: "new prompt"})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.DisplayName != "Preserve Lists Agent" {
		t.Errorf("expected DisplayName preserved, got %q", stored.DisplayName)
	}
	if stored.ModelPrimary != "claude-sonnet-4-6" {
		t.Errorf("expected ModelPrimary preserved, got %q", stored.ModelPrimary)
	}
	if len(stored.Capabilities) != 2 || stored.Capabilities[0] != "cap-a" {
		t.Errorf("expected Capabilities preserved, got %v", stored.Capabilities)
	}
	if len(stored.AllowedTools) != 1 || stored.AllowedTools[0] != "tool_*" {
		t.Errorf("expected AllowedTools preserved, got %v", stored.AllowedTools)
	}
	if stored.SystemPrompt != "new prompt" {
		t.Errorf("expected SystemPrompt updated, got %q", stored.SystemPrompt)
	}
}

// TestUpdateAgent_ExplicitNonEmptyValuesOverwritePersisted covers the inverse
// direction of the zero-value-preserves-existing merge: every field the
// caller DOES supply (non-empty/non-nil) must actually overwrite what was
// persisted, not just leave it — the existing suite only ever asserted the
// omitted-field-preserves-existing half.
func TestUpdateAgent_ExplicitNonEmptyValuesOverwritePersisted(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("overwrite-agent")
	p.Role = domain.RoleSpecialist
	p.DisplayName = "Old Name"
	p.SystemPrompt = "old prompt"
	p.ModelPrimary = "claude-old"
	p.ModelFallbacks = []string{"old-fallback"}
	p.Capabilities = []string{"old-cap"}
	p.AllowedTools = []string{"old_tool_*"}
	p.Status = domain.StatusActive
	profiles.store[p.ID] = p

	update := domain.AgentProfile{
		ID:             p.ID,
		Role:           domain.RoleArchitect,
		DisplayName:    "New Name",
		SystemPrompt:   "new prompt",
		ModelPrimary:   "claude-new",
		ModelFallbacks: []string{"new-fallback"},
		Capabilities:   []string{"new-cap"},
		AllowedTools:   []string{"new_tool_*"},
	}
	if err := svc.UpdateAgent(ctx, update); err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.Role != domain.RoleArchitect {
		t.Errorf("Role = %q, want overwritten to architect", stored.Role)
	}
	if stored.DisplayName != "New Name" {
		t.Errorf("DisplayName = %q, want overwritten", stored.DisplayName)
	}
	if stored.SystemPrompt != "new prompt" {
		t.Errorf("SystemPrompt = %q, want overwritten", stored.SystemPrompt)
	}
	if stored.ModelPrimary != "claude-new" {
		t.Errorf("ModelPrimary = %q, want overwritten", stored.ModelPrimary)
	}
	if len(stored.ModelFallbacks) != 1 || stored.ModelFallbacks[0] != "new-fallback" {
		t.Errorf("ModelFallbacks = %v, want overwritten to [new-fallback]", stored.ModelFallbacks)
	}
	if len(stored.Capabilities) != 1 || stored.Capabilities[0] != "new-cap" {
		t.Errorf("Capabilities = %v, want overwritten to [new-cap]", stored.Capabilities)
	}
	if len(stored.AllowedTools) != 1 || stored.AllowedTools[0] != "new_tool_*" {
		t.Errorf("AllowedTools = %v, want overwritten to [new_tool_*]", stored.AllowedTools)
	}
	// Status/CreatedAt remain unexposed by the update DTO — always preserved,
	// not part of the "explicit value overwrites" direction under test here.
	if stored.Status != domain.StatusActive {
		t.Errorf("Status = %q, want preserved as active (not exposed by UpdateAgent)", stored.Status)
	}
}

func TestUpdateAgent_OmittedSystemPrompt_PreservesExisting(t *testing.T) {
	svc, profiles, _ := newService()
	ctx := context.Background()

	p := validProfile("preserve-prompt-agent")
	p.SystemPrompt = "original prompt"
	profiles.store[p.ID] = p

	// Caller updates only capabilities, leaving systemPrompt empty in the request.
	err := svc.UpdateAgent(ctx, domain.AgentProfile{ID: p.ID, Capabilities: []string{"new-cap"}})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	stored, _ := profiles.FindByID(ctx, p.ID)
	if stored.SystemPrompt != "original prompt" {
		t.Errorf("expected SystemPrompt preserved, got %q", stored.SystemPrompt)
	}
	if len(stored.Capabilities) != 1 || stored.Capabilities[0] != "new-cap" {
		t.Errorf("expected Capabilities updated, got %v", stored.Capabilities)
	}
}
