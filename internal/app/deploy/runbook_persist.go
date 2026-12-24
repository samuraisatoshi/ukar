package depapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// runbook_persist.go — CD-DEPLOY-RUNBOOK-COMPILER W1-04.
// Persists a CompiledRunbook through the EXISTING runbook engine (EP-116):
// versioning, export/import, audit and ukar-cli execution come for free. The
// runbook id is deterministic (deploy-<service>-<env>) and recompiling without
// a manifest change is a NO-OP — the version only moves when content moves.

// RunbookRegistry is the slice of the runbook application service this use
// case needs (ISP). Implemented by runbookapp.Service.
type RunbookRegistry interface {
	Show(ctx context.Context, workspaceID, id string) (runbook.Runbook, error)
	Register(ctx context.Context, r runbook.Runbook) (runbook.Runbook, error)
}

// CompileResult reports one compile(+persist) run.
type CompileResult struct {
	RunbookID   string
	Version     int
	Registered  bool // false ⇒ dry-run or no-op (content unchanged)
	DryRun      bool
	RuntimeName string
	Runbook     deploy.CompiledRunbook
}

// RunbookCompileUseCase composes compile → convert → upsert-if-changed.
type RunbookCompileUseCase struct {
	compiler *RunbookCompileService
	registry RunbookRegistry
}

// NewRunbookCompileUseCase wires the use case.
func NewRunbookCompileUseCase(compiler *RunbookCompileService, registry RunbookRegistry) *RunbookCompileUseCase {
	return &RunbookCompileUseCase{compiler: compiler, registry: registry}
}

// CompileAndPersist compiles (service, env) and, unless dryRun, upserts the
// deployment runbook in workspaceID. Recompiling identical content does NOT
// bump the version (no-op detected by content comparison, not hashes — the
// comparison is total over the persisted fields).
func (u *RunbookCompileUseCase) CompileAndPersist(ctx context.Context, p CompileParams, workspaceID string, dryRun bool) (CompileResult, error) {
	compiled, err := u.compiler.Compile(ctx, p)
	if err != nil {
		return CompileResult{}, err
	}
	res := CompileResult{RunbookID: compiled.ID(), RuntimeName: compiled.RuntimeName, Runbook: compiled, DryRun: dryRun}
	if dryRun {
		return res, nil
	}
	if u.registry == nil {
		return CompileResult{}, fmt.Errorf("depapp: compile-persist: runbook registry not wired")
	}

	desired := ToDeploymentRunbook(workspaceID, compiled)
	existing, gerr := u.registry.Show(ctx, workspaceID, desired.ID)
	switch {
	case gerr == nil:
		// No-op only when content matches AND the runbook is active — an
		// inactive runbook must be re-registered so Register reactivates it
		// (review Major: deactivated runbooks were unrecoverable by recompile).
		if existing.Active && runbook.SameContent(existing, desired) {
			res.Version = existing.Version
			return res, nil // no-op: manifest unchanged ⇒ runbook unchanged
		}
	case errors.Is(gerr, runbook.ErrRunbookNotFound):
		// first compile — proceed to Register
	default:
		// A transient store error is NOT "does not exist" — registering here
		// would silently bump the version (review Major: never swallow).
		return CompileResult{}, fmt.Errorf("depapp: compile-persist %s: read existing: %w", desired.ID, gerr)
	}
	registered, rerr := u.registry.Register(ctx, desired)
	if rerr != nil {
		return CompileResult{}, fmt.Errorf("depapp: compile-persist %s: %w", desired.ID, rerr)
	}
	res.Version = registered.Version
	res.Registered = true
	return res, nil
}

// ToDeploymentRunbook converts a CompiledRunbook into the runbook engine's
// model: type=deployment, every step target=local (gcloud runs under the
// human's credential), phase name prefixed on each step description.
func ToDeploymentRunbook(workspaceID string, c deploy.CompiledRunbook) runbook.Runbook {
	var steps []runbook.Step
	for _, ph := range c.Phases {
		for _, st := range ph.Steps {
			steps = append(steps, runbook.Step{
				Description: fmt.Sprintf("[%s] %s", ph.Name, st.Description),
				Command:     st.Command,
				Target:      runbook.TargetLocal,
				Confirm:     st.Confirm,
				TimeoutSec:  st.TimeoutSec,
			})
		}
	}
	return runbook.Runbook{
		ID:          c.ID(),
		WorkspaceID: workspaceID,
		Title:       fmt.Sprintf("Deployment %s → %s (%s)", c.Service, c.RuntimeName, c.Env),
		Description: fmt.Sprintf("Runbook de deployment COMPILADO (deploy.runbook-compile) a partir do manifest %s/%s — não editar à mão; recompile após mudar o manifest. Idempotente: greenfield e brownfield no mesmo runbook.", c.Service, c.Env),
		Type:        runbook.TypeDeployment,
		Steps:       steps,
	}
}
