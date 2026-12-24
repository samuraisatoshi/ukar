// Package workspace provides utilities for resolving workspace roots from
// arbitrary filesystem paths. It is stdlib-only (os, path/filepath) and has
// no dependency on internal/domain or internal/app.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrNoWorkspaceMarker is returned by FileWorkspaceResolver.Resolve when no
// workspace marker (go.mod or .git) is found anywhere in the path hierarchy
// up to the filesystem root.
var ErrNoWorkspaceMarker = errors.New("workspace: no go.mod or .git marker found in path hierarchy")

// markers are the filenames/dirnames that identify a workspace root. The
// resolver stops at the first directory that contains any of these entries.
var markers = []string{"go.mod", ".git"}

// ResolveResult holds the outcome of a successful workspace resolution.
type ResolveResult struct {
	// Root is the absolute path of the workspace root directory — the
	// directory that contains the first marker found while walking upward.
	Root string

	// WorkspaceID is a stable identifier derived from the root directory's
	// base name (filepath.Base(Root)). It is suitable for use as the
	// workspace_id column in the domainmap tables.
	//
	// Note: two distinct workspaces on the same machine may share a base name
	// (e.g. both named "src"). Callers that need global uniqueness should
	// post-process WorkspaceID (e.g. hash Root or use the full path).
	WorkspaceID string
}

// FileWorkspaceResolver resolves a workspace root and derives a stable
// workspace_id from a given filesystem path by walking up the directory tree
// looking for well-known project markers (go.mod, .git).
//
// It is safe for concurrent use after construction.
type FileWorkspaceResolver struct{}

// NewFileWorkspaceResolver returns a ready-to-use FileWorkspaceResolver.
func NewFileWorkspaceResolver() *FileWorkspaceResolver {
	return &FileWorkspaceResolver{}
}

// Resolve walks up the directory tree starting from path until it finds a
// directory containing a workspace marker (go.mod or .git). It returns the
// absolute root path and a workspace_id derived from the root directory name.
//
// Behaviour:
//   - If path is a file, the search begins in its parent directory.
//   - If path is a directory, the search begins in that directory.
//   - Symlinks are not followed; filepath.Abs is used for canonicalisation.
//   - If the filesystem root is reached without finding a marker,
//     ErrNoWorkspaceMarker is returned.
//   - If path does not exist, a wrapped os.Stat error is returned.
func (r *FileWorkspaceResolver) Resolve(path string) (ResolveResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ResolveResult{}, fmt.Errorf("workspace: resolve abs path %q: %w", path, err)
	}

	info, err := os.Stat(abs)
	if err != nil {
		return ResolveResult{}, fmt.Errorf("workspace: stat %q: %w", abs, err)
	}

	// Start search from the directory containing path (or path itself if dir).
	searchDir := abs
	if !info.IsDir() {
		searchDir = filepath.Dir(abs)
	}

	root, err := findMarker(searchDir)
	if err != nil {
		return ResolveResult{}, err
	}

	return ResolveResult{
		Root:        root,
		WorkspaceID: filepath.Base(root),
	}, nil
}

// findMarker walks upward from dir looking for any entry in markers. It returns
// the first directory that contains a marker, or ErrNoWorkspaceMarker when the
// filesystem root is reached.
func findMarker(dir string) (string, error) {
	current := dir
	for {
		for _, marker := range markers {
			candidate := filepath.Join(current, marker)
			if _, err := os.Stat(candidate); err == nil {
				return current, nil
			}
		}

		parent := filepath.Dir(current)
		if parent == current {
			// Reached the filesystem root (e.g. "/" on Unix, "C:\" on Windows).
			return "", ErrNoWorkspaceMarker
		}
		current = parent
	}
}
