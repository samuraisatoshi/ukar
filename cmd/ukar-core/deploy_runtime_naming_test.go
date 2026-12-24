package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// CD-DEPLOY-REVERSE-ENGINEER-RUNTIME-NAME: the adapter reads the naming
// convention from the SCOPE workspace env map, like the runbook compiler.

type rnWorkspaceFinder struct {
	w   *workspace.Workspace
	err error
	id  string // last id asked for
}

func (f *rnWorkspaceFinder) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	f.id = id
	return f.w, f.err
}

func TestWorkspaceRuntimeNaming_AcmeApi(t *testing.T) {
	f := &rnWorkspaceFinder{w: &workspace.Workspace{Envs: map[string]string{
		"runtime_prefix":         "acme-api-",
		"runtime_name_overrides": "core-api=acme-api-backend",
	}}}
	n, err := workspaceRuntimeNaming{ws: f, scope: "acme-api"}.Naming(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f.id != "acme-api" {
		t.Errorf("adapter must read the SCOPE workspace, asked for %q", f.id)
	}
	if got := n.Resolve(deploy.Manifest{Service: "core-api"}); got != "acme-api-backend" {
		t.Errorf("core-api resolves to %q, want acme-api-backend (override)", got)
	}
	if got := n.Resolve(deploy.Manifest{Service: "email-sender-go"}); got != "acme-api-email-sender-go" {
		t.Errorf("email-sender-go resolves to %q, want acme-api-email-sender-go (prefix)", got)
	}
}

func TestWorkspaceRuntimeNaming_NoConfigKeepsLogicalName(t *testing.T) {
	f := &rnWorkspaceFinder{w: &workspace.Workspace{}}
	n, err := workspaceRuntimeNaming{ws: f, scope: "W"}.Naming(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := n.Resolve(deploy.Manifest{Service: "api"}); got != "api" {
		t.Errorf("a workspace without runtime_prefix keeps the logical name, got %q", got)
	}
}

// A lookup failure is an error: no silent fallback to the logical name.
func TestWorkspaceRuntimeNaming_LookupFailureIsAnError(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name string
		f    *rnWorkspaceFinder
		want string
	}{
		{"finder error", &rnWorkspaceFinder{err: boom}, "db down"},
		{"workspace missing", &rnWorkspaceFinder{}, "not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := workspaceRuntimeNaming{ws: tc.f, scope: "ORCH"}.Naming(context.Background())
			if err == nil || !strings.Contains(err.Error(), "ORCH") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error that names ORCH and %q, got %v", tc.want, err)
			}
		})
	}
}
