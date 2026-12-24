package main

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// deploy_runtime_naming.go — reads runtime_prefix / runtime_name_overrides from
// the SCOPE workspace envs (docs/oracle-guides/deploy-scan-reconcile.md).

// workspaceRuntimeNaming implements depapp.RuntimeNamingSource.
type workspaceRuntimeNaming struct {
	ws    workspaceFinder
	scope string
}

func (n workspaceRuntimeNaming) Naming(ctx context.Context) (deploy.RuntimeNaming, error) {
	w, err := n.ws.FindByID(ctx, n.scope)
	if err != nil {
		return deploy.RuntimeNaming{}, fmt.Errorf("workspace %q lookup failed: %w", n.scope, err)
	}
	if w == nil {
		return deploy.RuntimeNaming{}, fmt.Errorf("workspace %q not found", n.scope)
	}
	return deploy.NewRuntimeNaming(w.Envs["runtime_prefix"], deploy.ParseRuntimeOverrides(w.Envs["runtime_name_overrides"])), nil
}
