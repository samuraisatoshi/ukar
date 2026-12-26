package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ErrDirectoryConflict is returned when relocating to a directory owned by another workspace.
var ErrDirectoryConflict = errors.New("workspace directory conflict")

// Relocate moves a workspace's Directory (and validates GitRoot) while preserving
// all metadata, vault_rel, language, and configuration fields.
func (s *WorkspaceService) Relocate(ctx context.Context, id, newDir, newGitRoot string) (*workspace.Workspace, error) {
	if strings.TrimSpace(newDir) == "" {
		return nil, errors.New("workspace.Relocate: directory is required")
	}
	cleanDir := filepath.Clean(strings.TrimSpace(newDir))
	if !filepath.IsAbs(cleanDir) {
		return nil, fmt.Errorf("workspace.Relocate: directory must be absolute: %q", newDir)
	}
	info, err := os.Stat(cleanDir)
	if err != nil {
		return nil, fmt.Errorf("workspace.Relocate: directory %q not accessible: %w", cleanDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace.Relocate: %q is not a directory", cleanDir)
	}
	if realDir, rerr := filepath.EvalSymlinks(cleanDir); rerr == nil {
		cleanDir = realDir
	}
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	other, ferr := s.repo.FindByDirectory(ctx, cleanDir)
	if ferr != nil && !errors.Is(ferr, workspace.ErrNotFound) {
		return nil, fmt.Errorf("workspace.Relocate: check directory conflict: %w", ferr)
	}
	if ferr == nil && other != nil && !strings.EqualFold(other.ID.String(), w.ID.String()) {
		return nil, fmt.Errorf("%w: directory %q is already assigned to workspace %q",
			ErrDirectoryConflict, cleanDir, other.ID.String())
	}
	all, lerr := s.repo.List(ctx, "")
	if lerr != nil {
		return nil, fmt.Errorf("workspace.Relocate: list workspaces for conflict check: %w", lerr)
	}
	for _, ex := range all {
		if ex == nil || strings.EqualFold(ex.ID.String(), w.ID.String()) {
			continue
		}
		exDir := filepath.Clean(ex.Directory)
		if realEx, rerr := filepath.EvalSymlinks(exDir); rerr == nil {
			exDir = realEx
		}
		if exDir == cleanDir {
			return nil, fmt.Errorf("%w: directory %q is already assigned to workspace %q",
				ErrDirectoryConflict, cleanDir, ex.ID.String())
		}
	}

	oldDir := filepath.Clean(w.Directory)
	if realOld, rerr := filepath.EvalSymlinks(oldDir); rerr == nil {
		oldDir = realOld
	}
	w.Directory = cleanDir
	if strings.TrimSpace(newGitRoot) != "" {
		cleanGit := filepath.Clean(strings.TrimSpace(newGitRoot))
		if _, verr := validateRepoRoot(cleanGit, cleanDir); verr != nil {
			return nil, fmt.Errorf("workspace.Relocate: invalid gitRoot: %w", verr)
		}
		w.GitRoot = cleanGit
	} else if w.GitRoot != "" {
		curGit := filepath.Clean(w.GitRoot)
		if realGit, rerr := filepath.EvalSymlinks(curGit); rerr == nil {
			curGit = realGit
		}
		if curGit == oldDir {
			if _, verr := validateRepoRoot(cleanDir, cleanDir); verr == nil {
				w.GitRoot = cleanDir
			} else {
				w.GitRoot = ""
			}
		} else {
			if _, verr := validateRepoRoot(w.GitRoot, cleanDir); verr != nil {
				return nil, fmt.Errorf("workspace.Relocate: existing gitRoot %q is outside new directory %q; pass gitRoot explicitly",
					w.GitRoot, cleanDir)
			}
		}
	}

	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.Relocate: %w", err)
	}
	return w, nil
}

// preserveExistingOnReregister copies metadata and configuration fields from an
// existing exact-ID workspace so idempotent Register never wipes them.
func preserveExistingOnReregister(dst, existing *workspace.Workspace) {
	if existing == nil {
		return
	}
	if dst.Metadata == nil {
		dst.Metadata = map[string]any{}
	}
	for k, v := range existing.Metadata {
		dst.Metadata[k] = v
	}
	if dst.Description == "" {
		dst.Description = existing.Description
	}
	if dst.PrimaryLanguage == "" {
		dst.PrimaryLanguage = existing.PrimaryLanguage
	}
	if len(dst.TechStack) == 0 && len(existing.TechStack) > 0 {
		dst.TechStack = append([]string(nil), existing.TechStack...)
	}
	if dst.DeployTarget == "" {
		dst.DeployTarget = existing.DeployTarget
	}
	if dst.RepoType == "" {
		dst.RepoType = existing.RepoType
	}
	if dst.VaultRel == "" {
		dst.VaultRel = existing.VaultRel
	}
	if dst.GitRoot == "" && existing.GitRoot != "" {
		if _, err := validateRepoRoot(existing.GitRoot, dst.Directory); err == nil {
			dst.GitRoot = existing.GitRoot
		}
	}
	if dst.ParentWorkspaceID == "" {
		dst.ParentWorkspaceID = existing.ParentWorkspaceID
	}
	if existing.WorkspaceType != "" && dst.WorkspaceType == workspace.TypeStandalone {
		dst.WorkspaceType = existing.WorkspaceType
	}
}
