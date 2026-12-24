package datahttp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// WorkspacePathProvider resolves a caller-supplied path to a safe absolute path
// confined within the active workspace's directory.
//
// When workspace_id is provided the root is workspace.Directory fetched from the
// repository. When workspace_id is absent the provider falls back to basePath
// (FILE_BASE_PATH) so existing callers without workspace_id continue to work.
type WorkspacePathProvider interface {
	Resolve(ctx context.Context, workspaceID, filePath string) (string, error)
}

// workspacePathAdapter is the default WorkspacePathProvider implementation.
type workspacePathAdapter struct {
	repo     domainws.WorkspaceRepository
	basePath string // FILE_BASE_PATH fallback
}

// NewWorkspacePathProvider builds a provider backed by wsRepo.
// basePath is used as root when workspaceID is empty (backward-compat fallback).
func NewWorkspacePathProvider(repo domainws.WorkspaceRepository, basePath string) WorkspacePathProvider {
	return &workspacePathAdapter{repo: repo, basePath: basePath}
}

// Resolve returns the safe absolute path for filePath within the caller's
// workspace GROUP (orchestrator + components, CD-FSGRP-A2). Relative paths anchor
// to the request workspace's own root; absolute paths are accepted inside any
// group root. Returns an error when the roots are indeterminate or the path
// escapes the group.
func (a *workspacePathAdapter) Resolve(ctx context.Context, workspaceID, filePath string) (string, error) {
	if strings.TrimSpace(filePath) == "" {
		return "", errors.New("file_path is required")
	}
	roots, err := a.resolveRoots(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	return fsconfine.Resolve(roots, filePath)
}

// resolveRoots returns the group's directories with the request workspace first
// (the anchor for relative paths). With no workspaceID it falls back to the
// FILE_BASE_PATH single root. Mirrors app/workspace.GroupRootsResolver ordering
// off the shared WorkspaceRepository.FindGroupMembers query (CD-FSGRP-C3).
func (a *workspacePathAdapter) resolveRoots(ctx context.Context, workspaceID string) ([]string, error) {
	if strings.TrimSpace(workspaceID) == "" {
		if strings.TrimSpace(a.basePath) == "" {
			return nil, errors.New("FILE_BASE_PATH not configured and no workspace_id provided")
		}
		return []string{a.basePath}, nil
	}
	members, err := a.repo.FindGroupMembers(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("workspace %q group not resolved: %w", workspaceID, err)
	}
	var primary string
	var primaryExternal []string
	var others []string
	for _, m := range members {
		if m == nil || strings.TrimSpace(m.Directory) == "" {
			continue
		}
		if m.ID.String() == workspaceID {
			primary = m.Directory
			for _, ep := range m.ExternalPaths {
				primaryExternal = append(primaryExternal, ep.Path)
			}
			continue
		}
		others = append(others, m.Directory)
	}
	if primary == "" {
		return nil, fmt.Errorf("workspace %q has no directory configured", workspaceID)
	}
	roots := append([]string{primary}, others...)
	// Approved external paths (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY) are additive
	// and scoped to the request workspace's own registrations.
	return append(roots, primaryExternal...), nil
}
