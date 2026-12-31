// Package cardtask — DispatchService (RF-16): provisions an isolated
// environment and builds a minimal teammate prompt from a TaskContract.
package cardtask

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/provision"
)

// EnvSelector picks the git worktree provisioner to use for a dispatch.
type EnvSelector interface {
	Pick() provision.Provisioner
}

// DispatchResult carries everything the caller needs to spawn a teammate.
type DispatchResult struct {
	TaskID       string   `json:"task_id"`
	Kind         string   `json:"kind"`
	WorktreePath string   `json:"worktree_path,omitempty"`
	EnvID        string   `json:"env_id,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	WorkerContract string   `json:"worker_contract"`
	Prompt         string   `json:"prompt"`
	AllowedTools   []string `json:"allowed_tools"`
}

// DispatchService provisions an isolated environment and builds a minimal
// context prompt for a teammate, then marks the CardTask as doing (RF-16).
type DispatchService struct {
	repo          domain.CardTaskRepository
	selector      EnvSelector
	clock         func() time.Time
	episodicBrief func(ctx context.Context, cardID, summary string) string
}

// WithEpisodicBrief attaches an optional fail-open episodic memory briefing loader for teammate prompts.
func (s *DispatchService) WithEpisodicBrief(fn func(ctx context.Context, cardID, summary string) string) *DispatchService {
	s.episodicBrief = fn
	return s
}

// NewDispatchService constructs the service.
func NewDispatchService(repo domain.CardTaskRepository, selector EnvSelector) *DispatchService {
	return &DispatchService{repo: repo, selector: selector, clock: time.Now}
}

// Dispatch transitions a CardTask from ready → doing, provisions its isolated
// git worktree, and returns the minimal prompt + tool list for the teammate.
func (s *DispatchService) Dispatch(ctx context.Context, taskID string) (DispatchResult, error) {
	task, err := s.repo.Get(ctx, taskID)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("dispatch: get task: %w", err)
	}
	if task.Status != domain.StatusReady {
		return DispatchResult{}, fmt.Errorf("dispatch: task %s is %s — must be ready: %w", taskID, task.Status, domain.ErrInvalidTransition)
	}

	if err := checkTaskDependenciesValidated(ctx, s.repo, task); err != nil {
		return DispatchResult{}, err
	}

	h, err := s.selector.Pick().Provision(taskID, "", taskID)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("dispatch: provision environment: %w", err)
	}

	prompt := buildTeammatePrompt(task.Contract, h)
	if s.episodicBrief != nil {
		if extra := s.episodicBrief(ctx, task.CardID, task.Contract.CardSummary); extra != "" {
			prompt = prompt + "\n" + extra
		}
	}

	if err := task.Transition(domain.StatusDoing); err != nil {
		return DispatchResult{}, fmt.Errorf("dispatch: transition: %w", err)
	}
	task.StartedAt = s.clock()
	task.WorktreePath = h.Path

	if err := s.repo.Update(ctx, task); err != nil {
		return DispatchResult{}, fmt.Errorf("dispatch: update task: %w", err)
	}

	res := DispatchResult{
		TaskID:         taskID,
		Kind:           string(h.Kind),
		WorktreePath:   h.Path,
		Branch:         h.Branch,
		WorkerContract: domain.WorkerContractHeader,
		Prompt:         prompt,
		AllowedTools:   task.Contract.AllowedTools,
	}
	return res, nil
}

// checkTaskDependenciesValidated enforces TaskContract.Dependencies
// (CD-CARDTASK-DEPS-ENFORCE): every declared dependency must have reached
// StatusValidated. A missing dependency propagates domain.ErrNotFound from
// Get; an existing but unvalidated dependency returns
// domain.ErrDependencyNotValidated. No-op when Dependencies is empty (zero
// blast radius on existing tasks). A free function (not a DispatchService
// method) so callers that only need the check — e.g. CD-KANBAN-NEXT-WORK's
// read-only frontier query — don't have to construct a full DispatchService
// (and its EnvSelector) just to reuse this gate.
func checkTaskDependenciesValidated(ctx context.Context, repo domain.CardTaskRepository, task domain.CardTask) error {
	for _, depID := range task.Contract.Dependencies {
		dep, err := repo.Get(ctx, depID)
		if err != nil {
			return fmt.Errorf("dispatch: dependency %s: %w", depID, err)
		}
		if dep.Status != domain.StatusValidated {
			return fmt.Errorf("dispatch: dependency %s is %s — must be validated: %w", depID, dep.Status, domain.ErrDependencyNotValidated)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// prompt builder (RF-16 minimal context)
// ---------------------------------------------------------------------------

// buildTeammatePrompt constructs the minimal prompt delivered to the teammate.
// It contains ONLY the TaskContract fields — the full Card description and
// sibling tasks are deliberately excluded to prevent context pollution.
func buildTeammatePrompt(c domain.TaskContract, h provision.Handle) string {
	var b strings.Builder
	b.WriteString(domain.WorkerContractHeader + "\n\n")
	b.WriteString("# Task: " + c.TaskID + "\n\n")
	b.WriteString("**Card context (summary only):** " + c.CardSummary + "\n\n")
	b.WriteString("**Unit:** `" + string(c.Unit.Type) + "` — " + c.Unit.Name + "\n\n")

	if len(c.Preconditions) > 0 {
		b.WriteString("**Preconditions:**\n")
		for _, p := range c.Preconditions {
			b.WriteString("- " + p + "\n")
		}
		b.WriteString("\n")
	}

	if len(c.Postconditions) > 0 {
		b.WriteString("**Postconditions (must hold on completion):**\n")
		for _, p := range c.Postconditions {
			b.WriteString("- " + p + "\n")
		}
		b.WriteString("\n")
	}

	if len(c.AcceptanceCriteria) > 0 {
		b.WriteString("**Acceptance criteria:**\n")
		for _, ac := range c.AcceptanceCriteria {
			b.WriteString("- " + ac + "\n")
		}
		b.WriteString("\n")
	}

	writeEnvironmentBlock(&b, h)
	b.WriteString("**Allowed tools:** " + strings.Join(c.AllowedTools, ", ") + "\n\n")
	b.WriteString("> You must not access the full Card, other Tasks, or tools outside the allowed list.\n")
	b.WriteString("\n## Output Policy\n")
	b.WriteString("- Comments: godoc/jsdoc signature only — never inline rationale\n")
	b.WriteString("- Style: present tense; no redundancy (don't describe what the name says); document optional param defaults; document protected methods and subclass contract on inheritable types\n")
	b.WriteString("- Reference if needed: `// See: vault://KB/<topic>` (durable KB entry, not card/task)\n")
	b.WriteString("- WHY lives in this doc and the vault — write behavior, not explanation\n")
	b.WriteString("\n## Design Invariants\n")
	b.WriteString("- Deep module: hide complexity, expose simplicity — interface grows = abstraction is wrong\n")
	b.WriteString("- Strategic over tactical: a working patch = design debt; stop and redesign if it feels hacky\n")
	b.WriteString("- Broken window: leave every file better than you found it\n")
	b.WriteString("- Change amplification: >3 files touched = stop, decompose or redesign\n")
	b.WriteString("- Cognitive load: change understandable without reading >2 other files · See: vault://KB/design-invariants\n")
	b.WriteString("\n## Validation Checklist\n")
	b.WriteString("- [ ] Each postcondition verified independently\n")
	b.WriteString("- [ ] Module interface simpler than its implementation\n")
	b.WriteString("- [ ] No new complexity without justification · LOC ≤ 550\n")
	b.WriteString("- [ ] No inline rationale comments · build passes · tests pass\n")
	return b.String()
}

// writeEnvironmentBlock renders the worktree path instructions.
func writeEnvironmentBlock(b *strings.Builder, h provision.Handle) {
	b.WriteString("**Worktree path:** `" + h.Path + "`\n\n")
}
