package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type fakeWorkspaceFinder struct {
	w   *workspace.Workspace
	err error
}

func (f fakeWorkspaceFinder) FindByID(context.Context, string) (*workspace.Workspace, error) {
	return f.w, f.err
}

// A terminal starts where the user would run Claude Code: the exact git checkout when the workspace has one,
// otherwise the workspace directory.
func TestTerminalWorkspaceDir(t *testing.T) {
	notFound := fmt.Errorf("%w: WS", workspace.ErrNotFound)
	for _, c := range []struct {
		name    string
		finder  fakeWorkspaceFinder
		want    string
		wantErr error
	}{
		{"prefers the git checkout", fakeWorkspaceFinder{w: &workspace.Workspace{GitRoot: "/repo", Directory: "/repos"}}, "/repo", nil},
		{"falls back to the directory", fakeWorkspaceFinder{w: &workspace.Workspace{Directory: "/repos"}}, "/repos", nil},
		{"a workspace without any directory", fakeWorkspaceFinder{w: &workspace.Workspace{}}, "", domainpty.ErrTerminalDir},
		{"an unknown workspace", fakeWorkspaceFinder{err: notFound}, "", workspace.ErrNotFound},
	} {
		got, err := terminalWorkspaceDir(c.finder)(context.Background(), "WS")
		if got != c.want || !errors.Is(err, c.wantErr) {
			t.Errorf("%s: got %q, %v; want %q, %v", c.name, got, err, c.want, c.wantErr)
		}
	}
}
