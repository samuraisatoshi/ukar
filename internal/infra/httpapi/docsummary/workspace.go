package docsummaryhttp

import (
	"context"
	"fmt"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// workspaceHeader carries the workspace id of a request.
const workspaceHeader = "X-Ukar-Workspace"

type workspaceKey struct{}

// WithWorkspaceID returns a context that carries the workspace id.
func WithWorkspaceID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, workspaceKey{}, id)
}

// WorkspaceIDFrom reads the workspace id. The bool is false when the id is absent or empty.
func WorkspaceIDFrom(ctx context.Context) (string, bool) {
	id, _ := ctx.Value(workspaceKey{}).(string)
	return id, id != ""
}

// GroupRootsResolver gives the filesystem roots of the group of a workspace, the request root first.
// The application workspace resolver satisfies it; this package does not import that type.
type GroupRootsResolver interface {
	RootsForWorkspace(ctx context.Context, workspaceID string) ([]string, error)
}

// WorkspaceRoots turns the workspace id of the context into the roots of its group.
type WorkspaceRoots struct {
	resolver GroupRootsResolver
}

// NewWorkspaceRoots builds the adapter. A nil resolver wraps ds.ErrInvalid.
func NewWorkspaceRoots(r GroupRootsResolver) (*WorkspaceRoots, error) {
	if r == nil {
		return nil, fmt.Errorf("docsummary http: the roots resolver is nil: %w", ds.ErrInvalid)
	}
	return &WorkspaceRoots{resolver: r}, nil
}

// Roots gives the roots of the workspace of the context.
// No id and no root are errors that wrap ds.ErrInvalid: there is no default path.
func (w *WorkspaceRoots) Roots(ctx context.Context) ([]string, error) {
	id, ok := WorkspaceIDFrom(ctx)
	if !ok {
		return nil, fmt.Errorf("docsummary http: the request has no workspace id (header %s): %w", workspaceHeader, ds.ErrInvalid)
	}
	roots, err := w.resolver.RootsForWorkspace(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("docsummary http: roots of workspace %q: %w", id, err)
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("docsummary http: workspace %q has no root: %w", id, ds.ErrInvalid)
	}
	return append([]string(nil), roots...), nil
}
