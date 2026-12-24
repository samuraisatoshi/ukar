package main

import (
	"context"
	"errors"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// deploy_workspace_existence.go — composition-root adapter backing
// deploy.manifest-set-write-delegation's delegate_workspace_id validation
// (Decision D, 2026-08-29). Reuses the existing workspaceFinder port (see
// deploy_runbook_compile.go) instead of a new repository — existence is a
// narrow read already served by WorkspaceRepository.FindByID.
type wsExistenceAdapter struct {
	ws workspaceFinder
}

func (a wsExistenceAdapter) Exists(ctx context.Context, id string) (bool, error) {
	w, err := a.ws.FindByID(ctx, id)
	if errors.Is(err, workspace.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return w != nil, nil
}
