package agentregistry_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

var clock = fixedClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}

// ── AgentProfileID ────────────────────────────────────────────────────────────

func TestAgentProfileID_ValidID(t *testing.T) {
	for _, id := range []string{"my-agent", "a", "agent-v2-test", "z" + strings.Repeat("x", 63)} {
		if err := agentregistry.AgentProfileID(id).Validate(); err != nil {
			t.Errorf("expected valid, got error for %q: %v", id, err)
		}
	}
}

func TestAgentProfileID_InvalidID(t *testing.T) {
	for _, id := range []string{
		"",          // empty
		"1starts",   // starts with digit
		"UpperCase", // uppercase
		"-leading",  // leading hyphen
		strings.Repeat("a", 65), // too long (>64)
	} {
		if err := agentregistry.AgentProfileID(id).Validate(); err == nil {
			t.Errorf("expected error for %q, got nil", id)
		}
	}
}

// ── AgentRole ────────────────────────────────────────────────────────────────

func TestAgentRole_AllValid(t *testing.T) {
	roles := []agentregistry.AgentRole{
		agentregistry.RoleOrchestrator, agentregistry.RoleSpecialist,
		agentregistry.RoleReviewer, agentregistry.RoleTester,
		agentregistry.RoleDocumenter, agentregistry.RoleSecurityAuditor,
		agentregistry.RoleArchitect, agentregistry.RoleDevOps,
	}
	if len(roles) != 8 {
		t.Fatalf("expected 8 roles, got %d", len(roles))
	}
	for _, r := range roles {
		if err := r.Validate(); err != nil {
			t.Errorf("expected valid role %q, got: %v", r, err)
		}
	}
}

func TestAgentRole_Invalid(t *testing.T) {
	if err := agentregistry.AgentRole("hacker").Validate(); err == nil {
		t.Error("expected error for unknown role")
	}
}

// ── AgentProfile.Validate ─────────────────────────────────────────────────────

func TestAgentProfile_Validate_OK(t *testing.T) {
	p := agentregistry.AgentProfile{
		ID:     "my-agent",
		Role:   agentregistry.RoleSpecialist,
		Status: agentregistry.StatusDraft,
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAgentProfile_Validate_SystemPromptTooLong(t *testing.T) {
	p := agentregistry.AgentProfile{
		ID:           "my-agent",
		Role:         agentregistry.RoleSpecialist,
		Status:       agentregistry.StatusDraft,
		SystemPrompt: strings.Repeat("x", 10_001),
	}
	if err := p.Validate(); err != agentregistry.ErrSystemPromptTooLong {
		t.Fatalf("expected ErrSystemPromptTooLong, got: %v", err)
	}
}

func TestAgentProfile_Validate_MissingStatus(t *testing.T) {
	p := agentregistry.AgentProfile{ID: "my-agent", Role: agentregistry.RoleSpecialist}
	if err := p.Validate(); !errors.Is(err, agentregistry.ErrInvalidStatus) {
		t.Errorf("expected ErrInvalidStatus for missing status, got: %v", err)
	}
}

func TestAgentStatus_Invalid(t *testing.T) {
	if err := agentregistry.AgentStatus("archived").Validate(); !errors.Is(err, agentregistry.ErrInvalidStatus) {
		t.Errorf("expected ErrInvalidStatus for unknown status, got: %v", err)
	}
}

func TestAgentStatus_Valid(t *testing.T) {
	for _, st := range []agentregistry.AgentStatus{agentregistry.StatusActive, agentregistry.StatusInactive, agentregistry.StatusDraft} {
		if err := st.Validate(); err != nil {
			t.Errorf("expected valid status %q, got: %v", st, err)
		}
	}
}

// ── Activate / Deactivate ─────────────────────────────────────────────────────

func TestAgentProfile_Activate_Deactivate(t *testing.T) {
	p := agentregistry.AgentProfile{
		ID:     "my-agent",
		Role:   agentregistry.RoleSpecialist,
		Status: agentregistry.StatusInactive,
	}
	if err := p.Activate(clock); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if p.Status != agentregistry.StatusActive {
		t.Fatalf("expected active, got %s", p.Status)
	}

	if err := p.Deactivate(clock); err != nil {
		t.Fatalf("Deactivate: %v", err)
	}
	if p.Status != agentregistry.StatusInactive {
		t.Fatalf("expected inactive, got %s", p.Status)
	}
}

func TestAgentProfile_Deactivate_BuiltIn(t *testing.T) {
	p := agentregistry.AgentProfile{
		ID:      "release-manager",
		Role:    agentregistry.RoleOrchestrator,
		Status:  agentregistry.StatusActive,
		BuiltIn: true,
	}
	if err := p.Deactivate(clock); err != agentregistry.ErrBuiltInMutationDenied {
		t.Fatalf("expected ErrBuiltInMutationDenied, got: %v", err)
	}
}

func TestAgentProfile_AlreadyActive(t *testing.T) {
	p := agentregistry.AgentProfile{Status: agentregistry.StatusActive}
	if err := p.Activate(clock); err != agentregistry.ErrAlreadyActive {
		t.Fatalf("expected ErrAlreadyActive, got: %v", err)
	}
}

func TestAgentProfile_AlreadyInactive(t *testing.T) {
	p := agentregistry.AgentProfile{Status: agentregistry.StatusInactive}
	if err := p.Deactivate(clock); err != agentregistry.ErrAlreadyInactive {
		t.Fatalf("expected ErrAlreadyInactive, got: %v", err)
	}
}

// ── Pure domain: no infra imports ─────────────────────────────────────────────
// Verified by go build / go vet — the package imports only stdlib.
