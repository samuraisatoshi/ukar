package datahttp

import (
	"context"
	"testing"

	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ── WorkspacePathProvider unit tests (CD-FSGRP-A2) ────────────────────────────
// Path-confinement itself is covered by internal/domain/pathsafe; here we test
// the provider's group-roots resolution + fallback around ConfineToGroup.

// stubWSRepo is a minimal in-memory WorkspaceRepository. FindGroupMembers returns
// the pre-seeded group for a workspace id (defaults to the workspace alone).
type stubWSRepo struct {
	workspaces map[string]*domainws.Workspace
	groups     map[string][]*domainws.Workspace
}

func (s *stubWSRepo) FindByID(_ context.Context, id string) (*domainws.Workspace, error) {
	if ws, ok := s.workspaces[id]; ok {
		return ws, nil
	}
	return nil, domainws.ErrNotFound
}
func (s *stubWSRepo) FindByDirectory(_ context.Context, _ string) (*domainws.Workspace, error) {
	return nil, domainws.ErrNotFound
}
func (s *stubWSRepo) List(_ context.Context, _ string) ([]*domainws.Workspace, error) {
	return nil, nil
}
func (s *stubWSRepo) Save(_ context.Context, _ *domainws.Workspace) error { return nil }
func (s *stubWSRepo) Delete(_ context.Context, _ string) error            { return nil }
func (s *stubWSRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (s *stubWSRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*domainws.Workspace, error) {
	return nil, nil
}
func (s *stubWSRepo) Search(_ context.Context, _ string) ([]*domainws.Workspace, error) {
	return nil, nil
}
func (s *stubWSRepo) FindGroupMembers(_ context.Context, id string) ([]*domainws.Workspace, error) {
	ws, ok := s.workspaces[id]
	if !ok {
		return nil, domainws.ErrNotFound
	}
	if g, ok := s.groups[id]; ok {
		return g, nil
	}
	return []*domainws.Workspace{ws}, nil
}

func mkWS(t *testing.T, id, dir string) *domainws.Workspace {
	t.Helper()
	seed := dir
	if seed == "" {
		seed = "/seed"
	}
	w, err := domainws.NewWorkspace(id, id, seed)
	if err != nil {
		t.Fatalf("NewWorkspace(%s): %v", id, err)
	}
	w.Directory = dir
	return w
}

func newStubProvider(t *testing.T, dir, basePath string) WorkspacePathProvider {
	t.Helper()
	repo := &stubWSRepo{workspaces: map[string]*domainws.Workspace{
		"WS1": mkWS(t, "WS1", dir),
	}}
	return NewWorkspacePathProvider(repo, basePath)
}

func TestProvider_WorkspaceID_ResolvesRelative(t *testing.T) {
	tmp := t.TempDir()
	p := newStubProvider(t, tmp, "")
	got, err := p.Resolve(context.Background(), "WS1", "data/file.csv")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := tmp + "/data/file.csv"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestProvider_WorkspaceID_UnknownWorkspace_Error(t *testing.T) {
	p := newStubProvider(t, t.TempDir(), "")
	if _, err := p.Resolve(context.Background(), "UNKNOWN", "file.csv"); err == nil {
		t.Fatal("expected error for unknown workspace")
	}
}

func TestProvider_NoWorkspaceID_FallsBackToBasePath(t *testing.T) {
	tmp := t.TempDir()
	p := newStubProvider(t, "/other", tmp)
	got, err := p.Resolve(context.Background(), "", "file.csv")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := tmp + "/file.csv"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestProvider_NoWorkspaceID_NoBasePath_Error(t *testing.T) {
	p := newStubProvider(t, "/other", "")
	if _, err := p.Resolve(context.Background(), "", "file.csv"); err == nil {
		t.Fatal("expected error when both workspaceID and basePath are empty")
	}
}

func TestProvider_WorkspaceID_TraversalRejected(t *testing.T) {
	p := newStubProvider(t, t.TempDir(), "")
	if _, err := p.Resolve(context.Background(), "WS1", "../../etc/passwd"); err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestProvider_EmptyFilePath_Error(t *testing.T) {
	tmp := t.TempDir()
	p := newStubProvider(t, tmp, tmp)
	if _, err := p.Resolve(context.Background(), "WS1", ""); err == nil {
		t.Fatal("expected error for empty file_path")
	}
}

// TestProvider_CrossGroup proves CD-FSGRP-A2: a component reaches a SIBLING
// component's directory via absolute path, but not a path outside the group.
func TestProvider_CrossGroup(t *testing.T) {
	orch := mkWS(t, "ORCH", "/grp/orch")
	comp := mkWS(t, "COMP", "/grp/comp")
	repo := &stubWSRepo{
		workspaces: map[string]*domainws.Workspace{"ORCH": orch, "COMP": comp},
		groups: map[string][]*domainws.Workspace{
			"COMP": {orch, comp}, // FindGroupMembers returns orchestrator-first
		},
	}
	p := NewWorkspacePathProvider(repo, "")

	// Absolute path in the sibling orchestrator root → accepted.
	if got, err := p.Resolve(context.Background(), "COMP", "/grp/orch/shared.csv"); err != nil || got != "/grp/orch/shared.csv" {
		t.Errorf("sibling-root absolute must be accepted, got %q err=%v", got, err)
	}
	// Absolute path outside the group → rejected.
	if _, err := p.Resolve(context.Background(), "COMP", "/etc/passwd"); err == nil {
		t.Error("path outside the group must be rejected")
	}
	// Relative anchors to the request workspace's own root (COMP).
	if got, err := p.Resolve(context.Background(), "COMP", "local.csv"); err != nil || got != "/grp/comp/local.csv" {
		t.Errorf("relative must anchor to request root, got %q err=%v", got, err)
	}
}
