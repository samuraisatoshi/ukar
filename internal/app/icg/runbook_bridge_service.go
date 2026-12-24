package icgapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// PlanStepRenderer renders the ordered runbook steps for one ICGExecutionPlan
// — DIP: RunbookBridgeService depends on this, not a concrete renderer. The
// Terraform-backed implementation lands in CD-ICG-TERRAFORM-STEP-RENDERER;
// this card ships the compile/persist plumbing against any renderer.
type PlanStepRenderer interface {
	Render(ctx context.Context, plan icg.ExecutionPlan) ([]runbook.Step, error)
}

// RunbookRegistry is the narrow slice of the runbook engine this bridge needs
// (ISP), satisfied structurally by runbookapp.Service — no import of depapp
// or runbookapp here: this port is declared by its consumer (icgapp), the
// same DIP convention internal/app/deploy already follows for its own
// identically-shaped RunbookRegistry. There is exactly one runbook registry
// in the system (one runbooks table); the "different registries" concern
// raised in grooming does not apply.
type RunbookRegistry interface {
	Show(ctx context.Context, workspaceID, id string) (runbook.Runbook, error)
	Register(ctx context.Context, r runbook.Runbook) (runbook.Runbook, error)
}

// RunbookCompileResult reports one bridge compile(+persist) run.
type RunbookCompileResult struct {
	RunbookID  string
	Version    int
	Registered bool // false ⇒ no-op (content unchanged) or registry not wired
}

// RunbookBridgeService renders an ICGExecutionPlan into a runbook.Runbook and
// persists it through the EXISTING runbook engine (EP-116) — versioning,
// export/import, audit and ukar-cli execution come for free; no new
// execution/versioning motor is invented (CD-ICG-RUNBOOK-COMPILE-BRIDGE).
// Mirrors internal/app/deploy's RunbookCompileUseCase.CompileAndPersist,
// sharing its no-op detector (runbook.SameContent) rather than duplicating it.
type RunbookBridgeService struct {
	store    icg.Store
	renderer PlanStepRenderer
	registry RunbookRegistry
}

// NewRunbookBridgeService wires the bridge.
func NewRunbookBridgeService(store icg.Store, renderer PlanStepRenderer, registry RunbookRegistry) *RunbookBridgeService {
	return &RunbookBridgeService{store: store, renderer: renderer, registry: registry}
}

// CompileAndPersist renders plan's steps and upserts the runbook identified
// by plan.ID (icg-plan-<scope>-<env> — the "icg-plan-" prefix never collides
// with deploy.runbook-compile's "deploy-<service>-<env>" in the same
// runbooks table). Recompiling with unchanged steps is a no-op
// (Registered=false, version untouched).
func (s *RunbookBridgeService) CompileAndPersist(ctx context.Context, plan icg.ExecutionPlan) (RunbookCompileResult, error) {
	if plan.WorkspaceID == "" {
		return RunbookCompileResult{}, fmt.Errorf("%w: plan has no workspace_id", icg.ErrInvalidWorkspaceID)
	}
	workspaceID := plan.WorkspaceID

	steps, err := s.renderer.Render(ctx, plan)
	if err != nil {
		return RunbookCompileResult{}, fmt.Errorf("icg runbook bridge: render: %w", err)
	}
	if len(steps) == 0 {
		return RunbookCompileResult{}, fmt.Errorf("icg runbook bridge: renderer produced zero steps for plan %s", plan.ID)
	}

	desired := runbook.Runbook{
		ID:          plan.ID,
		WorkspaceID: workspaceID,
		Title:       fmt.Sprintf("ICG execution plan %s (%s)", plan.Scope, plan.Env),
		Description: fmt.Sprintf("Runbook de execução COMPILADO (ICGExecutionPlan %s) — não editar à mão; recompile o plano após mudar as configurações referenciadas.", plan.ID),
		Type:        runbook.TypeInfraProvision,
		Steps:       steps,
	}

	result := RunbookCompileResult{RunbookID: desired.ID}
	if s.registry == nil {
		return result, nil
	}

	existing, err := s.registry.Show(ctx, desired.WorkspaceID, desired.ID)
	switch {
	case err == nil:
		if existing.Active && runbook.SameContent(existing, desired) {
			result.Version = existing.Version
			return result, nil
		}
	case errors.Is(err, runbook.ErrRunbookNotFound):
		// first compile — proceed to Register
	default:
		// A transient store error is NOT "does not exist" — registering here
		// would silently bump the version.
		return RunbookCompileResult{}, fmt.Errorf("icg runbook bridge: read existing runbook %s: %w", desired.ID, err)
	}

	registered, err := s.registry.Register(ctx, desired)
	if err != nil {
		return RunbookCompileResult{}, fmt.Errorf("icg runbook bridge: register %s: %w", desired.ID, err)
	}
	result.Version = registered.Version
	result.Registered = true
	return result, nil
}
