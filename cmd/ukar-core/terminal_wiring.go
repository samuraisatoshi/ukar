package main

import (
	"context"
	"net/http"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	terminalhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/terminal"
	infrapty "github.com/samuraisatoshi/ukar/internal/infra/pty"
)

// terminalWorkspaceLookup is the one registry lookup the terminal needs.
type terminalWorkspaceLookup interface {
	FindByID(ctx context.Context, id string) (*workspace.Workspace, error)
}

// terminalWorkspaceDir resolves the directory a workspace's terminal starts in: the exact git checkout when the
// workspace has one (where the user would run Claude Code), otherwise the workspace directory. The request only
// ever names a workspace; the path always comes from the registry.
func terminalWorkspaceDir(repo terminalWorkspaceLookup) terminalhttp.DirResolver {
	return func(ctx context.Context, workspaceID string) (string, error) {
		w, err := repo.FindByID(ctx, workspaceID)
		if err != nil {
			return "", err
		}
		switch {
		case w.GitRoot != "":
			return w.GitRoot, nil
		case w.Directory != "":
			return w.Directory, nil
		}
		return "", domainpty.ErrTerminalDir
	}
}

// registerTerminal serves the console terminal API (CD-WEB-MC-TERMINAL-PANEL) on the PTY session manager. Its routes
// sit behind the same-console guard (terminal_guard.go). When an API token is configured it is required here even
// from the loopback, because a terminal is code execution as the user.
func registerTerminal(deps coreDeps, mux *http.ServeMux, mgr *infrapty.InMemorySessionManager) {
	mgr.SetLogger(deps.logger)
	terminalhttp.NewHandlers(mgr, terminalWorkspaceDir(deps.wsRepo), deps.token).Register(mux)
}
