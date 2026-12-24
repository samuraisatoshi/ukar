package main

import (
	"context"

	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	runbookforgehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/runbookforge"
)

var _ runbookforgehttp.WorkspacePathResolver = (*runbookPathResolver)(nil)

// runbookPathResolver adapts workspace.WorkspaceResolver to the narrow
// WorkspacePathResolver port the runbookforge observe endpoint needs: it maps a
// native Bash execution's cwd to the workspace that owns it, returning ok=false
// when no workspace does (so the observation is discarded, never mis-attributed
// — e.g. a native Bash in a project not served by this ukar-core).
type runbookPathResolver struct {
	resolver *domainws.WorkspaceResolver
}

func newRunbookPathResolver(repo domainws.WorkspaceRepository) *runbookPathResolver {
	return &runbookPathResolver{resolver: domainws.NewWorkspaceResolver(repo)}
}

func (a *runbookPathResolver) ResolveWorkspaceID(ctx context.Context, absPath string) (string, bool) {
	w, err := a.resolver.ResolveFromAbsPath(ctx, absPath)
	if err != nil || w == nil {
		return "", false
	}
	return w.ID.String(), true
}
