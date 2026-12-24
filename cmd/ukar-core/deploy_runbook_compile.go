package main

import (
	"context"
	"fmt"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// deploy_runbook_compile.go — composition-root adapter for
// deploy.runbook-compile (CD-DEPLOY-RUNBOOK-COMPILER W1-05). Resolves the
// orchestrator naming convention (runtime_prefix / runtime_name_overrides) and
// the env→project registry from the SCOPE workspace at call time, then runs
// compile(+persist) through the app use case.

// workspaceFinder is the slice of the workspace repo this adapter needs.
type workspaceFinder interface {
	FindByID(ctx context.Context, id string) (*workspace.Workspace, error)
}

type runbookCompileScopeAdapter struct {
	ws        workspaceFinder
	requestor string
	scope     string
	manifests deploy.ManifestRepo
	registry  depapp.RunbookRegistry
}

func (a *runbookCompileScopeAdapter) Compile(ctx context.Context, service string, env deploy.Env, dryRun bool) (depapp.CompileResult, error) {
	w, err := a.ws.FindByID(ctx, a.scope)
	if err != nil || w == nil {
		return depapp.CompileResult{}, fmt.Errorf("runbook-compile: workspace %q not resolvable: %v", a.scope, err)
	}
	// Persisting is a WRITE on the scope's deployment runbook — read access to
	// the manifest (EP-117 CanRead) is not enough authority (review Major): a
	// consumer could otherwise bump/reactivate the orchestrator's runbook.
	// Allowed: the orchestrator itself, or the manifest owner. Dry-run stays
	// open to any reader.
	if !dryRun && a.requestor != a.scope {
		m, merr := a.manifests.GetManifest(ctx, service, env)
		if merr != nil {
			return depapp.CompileResult{}, fmt.Errorf("runbook-compile: manifest read: %w", merr)
		}
		if !m.CanWrite(a.requestor) {
			// Authority denial é 403 via shared.ErrForbidden — sentinel de
			// domínio, não do adapter HTTP (review Minor de layering).
			return depapp.CompileResult{}, fmt.Errorf("runbook-compile: workspace %q is not the owner of %s/%s. Use dry_run or ask the owner: %w", a.requestor, service, env, shared.ErrForbidden)
		}
	}
	compiler := depapp.NewRunbookCompileService(a.manifests, depapp.NewGcloudStepRenderer(), workspaceCloudProjects{w: w})
	uc := depapp.NewRunbookCompileUseCase(compiler, a.registry)
	params := depapp.CompileParams{
		Service:          service,
		Env:              env,
		WorkspaceID:      a.scope,
		RuntimePrefix:    w.Envs["runtime_prefix"],
		RuntimeOverrides: parseRuntimeOverrides(w.Envs["runtime_name_overrides"]),
	}
	return uc.CompileAndPersist(ctx, params, a.scope, dryRun)
}

// workspaceCloudProjects resolves env→project from the workspace registry
// (workspace.cloud-project-add). Missing entry = fatal compile error upstream.
type workspaceCloudProjects struct{ w *workspace.Workspace }

func (r workspaceCloudProjects) ProjectFor(_ context.Context, env deploy.Env) (string, error) {
	for _, cp := range r.w.CloudProjects {
		if cp.Env == string(env) {
			return cp.ID, nil
		}
	}
	return "", fmt.Errorf("no cloud project registered for env %q in workspace %q (workspace.cloud-project-add)", env, r.w.ID)
}

// parseRuntimeOverrides parses "logical=physical,...": the rule lives in the
// domain (deploy.ParseRuntimeOverrides).
func parseRuntimeOverrides(s string) map[string]string {
	return deploy.ParseRuntimeOverrides(s)
}
