// Package workspacefs reads files confined to a workspace's group roots through
// os.Root, bounded in size and lines (ref:file adapter, CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
package workspacefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// RootsResolver gives the roots a workspace may read (app/workspace.GroupRootsResolver).
type RootsResolver interface {
	RootsForWorkspace(ctx context.Context, workspaceID string) ([]string, error)
}

// Reader implements ref.FileReader.
type Reader struct{ roots RootsResolver }

var _ ref.FileReader = (*Reader)(nil)

// NewReader builds a confined reader over the workspace roots.
func NewReader(roots RootsResolver) *Reader { return &Reader{roots: roots} }

// ReadLines reads lines from..to of path inside the roots of workspaceID and stops at to.
// Relative paths anchor to the first root; files over fsconfine.MaxReadBytes are refused.
func (r *Reader) ReadLines(ctx context.Context, workspaceID, path string, from, to int) ([]string, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: X-Ukar-Workspace header is required", ref.ErrBadRef)
	}
	roots, err := r.roots.RootsForWorkspace(ctx, workspaceID)
	if err != nil || len(roots) == 0 {
		return nil, fmt.Errorf("%w: workspace %s is unknown or has no roots to read from", ref.ErrBadRef, workspaceID)
	}
	f, err := fsconfine.OpenRegular(roots, path, fsconfine.MaxReadBytes, filemanager.IsSensitive)
	if err != nil {
		return nil, mapOpenErr(path, err)
	}
	defer f.Close()
	lines, _, err := fsconfine.ReadLineRange(f, from, to)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	return lines, nil
}

// mapOpenErr maps a confined-open error to the ref error kinds.
func mapOpenErr(path string, err error) error {
	switch {
	case errors.Is(err, fsconfine.ErrOutsideRoots), errors.Is(err, fsconfine.ErrSensitive):
		return fmt.Errorf("%w: %v", ref.ErrForbidden, err)
	case errors.Is(err, fsconfine.ErrNotRegular), errors.Is(err, fsconfine.ErrTooLarge):
		return fmt.Errorf("%w: %v", ref.ErrBadRef, err)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: file %s not found", ref.ErrUnknownRef, filepath.Base(path))
	}
	return fmt.Errorf("read %s: %w", filepath.Base(path), err)
}
