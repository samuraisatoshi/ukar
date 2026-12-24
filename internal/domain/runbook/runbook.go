// Package runbook is the domain for named, versioned command sequences that a
// human executes via ukar-cli under their own authority — including steps the
// agent's governance forbids it from running directly (EP-116).
package runbook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// StepTarget selects where a step runs.
type StepTarget string

const (
	// TargetCore dispatches the step to ukar-core (system_bash-async/pty) — headless.
	TargetCore StepTarget = "core"
	// TargetLocal runs the step in the user's shell — inherits env/ADC/credentials.
	TargetLocal StepTarget = "local"
)

// Prompt describes an expected interactive prompt and how the engine reacts,
// enabling driven pty/tmux execution instead of a blocking stdin read.
type Prompt struct {
	Match   string `json:"match"`              // substring the engine waits for on the pty
	Respond string `json:"respond,omitempty"`  // text injected when Match is seen
	AskUser bool   `json:"ask_user,omitempty"` // when true, the CLI asks the human instead of auto-responding
}

// Step is a single command in a runbook.
type Step struct {
	Index       int        `json:"index"`
	Description string     `json:"description"`
	Command     string     `json:"command"`
	Target      StepTarget `json:"target"`
	Interactive bool       `json:"interactive,omitempty"`
	Confirm     bool       `json:"confirm,omitempty"`
	TimeoutSec  int        `json:"timeout_sec,omitempty"`
	Requires    []string   `json:"requires,omitempty"`
	Expected    string     `json:"expected,omitempty"`
	Prompts     []Prompt   `json:"prompts,omitempty"`
}

// Runbook is a named, versioned sequence of steps, scoped to a workspace.
type Runbook struct {
	ID          string      `json:"id"`
	WorkspaceID string      `json:"workspace_id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Type        RunbookType `json:"type,omitempty"`
	Steps       []Step      `json:"steps"`
	Chain       []ChainLink `json:"chain,omitempty"`
	Version     int         `json:"version"`
	Active      bool        `json:"active"`
	CreatedAt   time.Time   `json:"created_at"`
}

// SameContent reports whether a and b have identical CONTENT — Title,
// Description, Type and Steps. Version, WorkspaceID, Active, and CreatedAt
// are lifecycle/identity fields, not content, and are deliberately excluded:
// this is the no-op detector compilers (deploy.runbook-compile,
// icg execution plans) use to decide whether recompiling the same source
// actually changed anything, so a version bump only happens on a real change.
func SameContent(a, b Runbook) bool {
	if a.Title != b.Title || a.Description != b.Description || a.Type != b.Type || len(a.Steps) != len(b.Steps) {
		return false
	}
	for i := range a.Steps {
		x, y := a.Steps[i], b.Steps[i]
		if x.Command != y.Command || x.Description != y.Description || x.Target != y.Target ||
			x.Confirm != y.Confirm || x.TimeoutSec != y.TimeoutSec || x.Expected != y.Expected {
			return false
		}
	}
	return true
}

// Domain sentinel errors.
var (
	ErrRunbookNotFound = errors.New("runbook: not found")
	ErrInvalidRunbook  = errors.New("runbook: invalid runbook")
	ErrInvalidStep     = errors.New("runbook: invalid step")
	ErrUnknownRunbookType = errors.New("runbook: unknown type")
	ErrInvalidChain       = errors.New("runbook: invalid chain")
)

// Validate enforces structural invariants for the whole runbook.
func (r Runbook) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("%w: id is required", ErrInvalidRunbook)
	}
	if strings.TrimSpace(r.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidRunbook)
	}
	if len(r.Steps) == 0 {
		return fmt.Errorf("%w: at least one step is required", ErrInvalidRunbook)
	}
	for i, s := range r.Steps {
		if err := s.Validate(); err != nil {
			return fmt.Errorf("step %d: %w", i, err)
		}
	}
	if r.Type != "" && !IsCanonicalType(r.Type) {
		return fmt.Errorf("%w: %q (see runbook.types for the canonical set)", ErrUnknownRunbookType, r.Type)
	}
	if err := validateChain(r.ID, r.Chain); err != nil {
		return err
	}
	return nil
}

// Validate enforces per-step invariants. The critical one is the no-hang
// guarantee: an interactive step MUST declare a positive timeout so the engine
// can never block indefinitely waiting on a prompt.
func (s Step) Validate() error {
	if strings.TrimSpace(s.Command) == "" {
		return fmt.Errorf("%w: command is required", ErrInvalidStep)
	}
	switch s.Target {
	case TargetCore, TargetLocal:
	default:
		return fmt.Errorf("%w: target must be 'core' or 'local', got %q", ErrInvalidStep, s.Target)
	}
	if s.Interactive && s.TimeoutSec <= 0 {
		return fmt.Errorf("%w: interactive step requires timeout_sec > 0 (no-hang invariant)", ErrInvalidStep)
	}
	for _, p := range s.Prompts {
		if strings.TrimSpace(p.Match) == "" {
			return fmt.Errorf("%w: prompt.match is required", ErrInvalidStep)
		}
		if !p.AskUser && p.Respond == "" {
			return fmt.Errorf("%w: prompt must set respond or ask_user", ErrInvalidStep)
		}
	}
	return nil
}

// RunbookStore is the persistence port for runbooks.
type RunbookStore interface {
	// Register upserts a runbook, bumping its version on update.
	Register(ctx context.Context, r Runbook) (Runbook, error)
	Get(ctx context.Context, workspaceID, id string) (Runbook, error)
	List(ctx context.Context, workspaceID string, activeOnly bool) ([]Runbook, error)
	Deactivate(ctx context.Context, workspaceID, id string) error
	// Delete physically removes a runbook (used by prune with hard=true).
	Delete(ctx context.Context, workspaceID, id string) error
}
