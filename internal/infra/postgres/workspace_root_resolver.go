package postgres

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceRootResolver implements vaulthttp.WorkspaceRootResolver using the
// Postgres workspace repository.
type WorkspaceRootResolver struct {
	repo workspace.WorkspaceRepository
}

// NewWorkspaceRootResolver returns a resolver backed by repo.
func NewWorkspaceRootResolver(repo workspace.WorkspaceRepository) *WorkspaceRootResolver {
	return &WorkspaceRootResolver{repo: repo}
}

// RootForWorkspace returns the registered Directory for the workspace identified
// by workspaceID. Returns ("", false) when not found or directory is empty.
func (r *WorkspaceRootResolver) RootForWorkspace(ctx context.Context, workspaceID string) (string, bool) {
	w, err := r.repo.FindByID(ctx, workspaceID)
	if err != nil || w == nil || w.Directory == "" {
		return "", false
	}
	return w.Directory, true
}

// VaultRootForWorkspace resolves both Directory and VaultRel for a workspace
// (CD-VAULT-WORKSPACE-SCOPE-HARDENING). VaultRel is orthogonal to GitRoot —
// consulted here so vault handlers honor a workspace's non-default vault path
// (e.g. UKAR-CLI-V3's obsidian_vault, CD-WORKSPACE-VAULTREL-FIELD) instead of
// always assuming the legacy "obsidian-vault" default. Returns ok=false under
// the same conditions as RootForWorkspace.
func (r *WorkspaceRootResolver) VaultRootForWorkspace(ctx context.Context, workspaceID string) (root, vaultRel string, ok bool) {
	w, err := r.repo.FindByID(ctx, workspaceID)
	if err != nil || w == nil || w.Directory == "" {
		return "", "", false
	}
	return w.Directory, w.VaultRel, true
}
