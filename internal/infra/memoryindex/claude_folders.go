package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// RootsProvider gives the filesystem roots of a workspace, the primary root first.
// The application workspace resolver satisfies it; this package does not import that type.
type RootsProvider interface {
	RootsForWorkspace(ctx context.Context, workspaceID string) ([]string, error)
}

// ClaudeFolders finds the memory folder that Claude Code keeps for the primary root of a workspace:
// <Home>/.claude/projects/<slug of the root>/memory. The caller gives no path. A folder, an index file or an archive
// folder that reaches outside the projects folder through a symbolic link is refused with ds.ErrOutsideProjects.
type ClaudeFolders struct {
	Roots RootsProvider
	Home  string
}

// Folder returns the adapters of the memory folder of the workspace. A workspace with no such folder wraps ds.ErrNoMemory.
func (c ClaudeFolders) Folder(ctx context.Context, workspaceID string) (ds.Folder, error) {
	if c.Roots == nil || c.Home == "" {
		return ds.Folder{}, fmt.Errorf("%w: the folder finder needs a roots provider and the user home", ds.ErrInvalid)
	}
	if strings.TrimSpace(workspaceID) == "" {
		return ds.Folder{}, fmt.Errorf("%w: the request has no workspace id", ds.ErrInvalid)
	}
	roots, err := c.Roots.RootsForWorkspace(ctx, workspaceID)
	if err != nil {
		return ds.Folder{}, fmt.Errorf("memoryindex: roots of workspace %q: %w", workspaceID, err)
	}
	if len(roots) == 0 || strings.TrimSpace(roots[0]) == "" {
		return ds.Folder{}, fmt.Errorf("%w: workspace %q has no root", ds.ErrNoMemory, workspaceID)
	}
	primary := filepath.Clean(roots[0])
	projects, err := realDir(filepath.Join(c.Home, ".claude", "projects"))
	if err != nil {
		return ds.Folder{}, fmt.Errorf("memoryindex: the projects folder of Claude Code: %w", err)
	}
	want := filepath.Join(projects, ds.ProjectSlug(primary), ds.MemoryDirName)
	dir, err := realDir(want)
	if err != nil {
		return ds.Folder{}, fmt.Errorf("memoryindex: memory folder of workspace %q (root %s): %w", workspaceID, primary, err)
	}
	index := filepath.Join(dir, ds.IndexFile)
	archive := filepath.Join(filepath.Dir(dir), ds.ArchiveDirName)
	for _, chk := range []struct{ path, parent string }{{dir, projects}, {index, dir}, {archive, projects}} {
		if err := confined(chk.path, chk.parent); err != nil {
			return ds.Folder{}, err
		}
	}
	return ds.Folder{
		Source: DirSource{Dir: dir},
		Index:  FileIndex{Path: index},
		Sink:   FileSink{Path: index, ArchiveDir: archive},
	}, nil
}

// realDir resolves the symbolic links of a folder. A missing path or a path that is not a folder wraps ds.ErrNoMemory.
func realDir(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("%w: %s does not exist", ds.ErrNoMemory, path)
	default:
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: %s is not a folder", ds.ErrNoMemory, path)
	}
	return real, nil
}

// confined checks that a path, once its links are resolved, stays inside the parent folder.
// A path that does not exist yet is fine: the index and the archive folder may not exist.
func confined(path, parent string) error {
	real, err := filepath.EvalSymlinks(path)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		return nil
	default:
		return fmt.Errorf("memoryindex: resolve %s: %w", path, err)
	}
	if rel, err := filepath.Rel(parent, real); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("%w: %s leads to %s, outside %s", ds.ErrOutsideProjects, path, real, parent)
	}
	return nil
}
