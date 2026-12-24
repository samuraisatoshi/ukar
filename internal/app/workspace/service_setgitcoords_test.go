package workspace_test

import (
	"context"
	"errors"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// sgcDepRepoStub is a minimal WorkspaceDepRepository for Link tests in this
// file — SaveDep just appends, the other methods are unused by these cases.
type sgcDepRepoStub struct {
	deps []workspace.WorkspaceDep
}

func (r *sgcDepRepoStub) FindDeps(context.Context, string) ([]workspace.WorkspaceDep, error) {
	return nil, nil
}
func (r *sgcDepRepoStub) FindDependents(context.Context, string) ([]workspace.WorkspaceDep, error) {
	return nil, nil
}
func (r *sgcDepRepoStub) SaveDep(_ context.Context, dep workspace.WorkspaceDep) error {
	r.deps = append(r.deps, dep)
	return nil
}
func (r *sgcDepRepoStub) DeleteDep(context.Context, string, string) error { return nil }

// CD-WORKSPACE-COMPONENT-PARENT-FIELD: repro of the exact bug Walaa reported —
// a component workspace could never be created because no interface accepted
// a parent_workspace_id. These tests cover the fix end to end at the service
// layer (SetGitCoords + Link), the layer right below the HTTP handlers and MCP
// schema that were also fixed in this card but aren't exercised by Go tests.

func TestSetGitCoords_ComponentWithoutParent_StillRejected(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	_, err := svc.SetGitCoords(context.Background(), "COMP", workspace.TypeComponent, "", "", "", "")
	if !errors.Is(err, workspace.ErrComponentRequiresParent) {
		t.Fatalf("err = %v, want ErrComponentRequiresParent", err)
	}
}

func TestSetGitCoords_ParentDoesNotExist_Errors(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	_, err := svc.SetGitCoords(context.Background(), "COMP", workspace.TypeComponent, "", "", "", "NOPE")
	if !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("err = %v, want it to wrap ErrNotFound", err)
	}
}

func TestSetGitCoords_ParentWrongType_Errors(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	other, err := workspace.NewWorkspace("OTHER-COMP", "OTHER-COMP", "/repo/other-comp")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(context.Background(), other); err != nil {
		t.Fatalf("Save(OTHER-COMP): %v", err)
	}
	svc := appworkspace.NewWorkspaceService(repo, nil)

	_, err = svc.SetGitCoords(context.Background(), "COMP", workspace.TypeComponent, "", "", "", "OTHER-COMP")
	if !errors.Is(err, workspace.ErrParentNotOrchestrator) {
		t.Fatalf("err = %v, want ErrParentNotOrchestrator", err)
	}
}

func TestSetGitCoords_SelfParent_Errors(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	_, err := svc.SetGitCoords(context.Background(), "COMP", workspace.TypeComponent, "", "", "", "COMP")
	if !errors.Is(err, workspace.ErrSelfParent) {
		t.Fatalf("err = %v, want ErrSelfParent", err)
	}
}

func TestSetGitCoords_ValidOrchestratorParent_PersistsAndSucceeds(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	orch, err := workspace.NewWorkspace("ORCH", "ORCH", "/repo/orch")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	orch.WorkspaceType = workspace.TypeOrchestrator
	if err := repo.Save(context.Background(), orch); err != nil {
		t.Fatalf("Save(ORCH): %v", err)
	}
	svc := appworkspace.NewWorkspaceService(repo, nil)

	got, err := svc.SetGitCoords(context.Background(), "COMP", workspace.TypeComponent, "", "", "", "ORCH")
	if err != nil {
		t.Fatalf("SetGitCoords: %v", err)
	}
	if got.ParentWorkspaceID != "ORCH" {
		t.Errorf("ParentWorkspaceID = %q, want %q", got.ParentWorkspaceID, "ORCH")
	}

	reloaded, err := repo.FindByID(context.Background(), "COMP")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.ParentWorkspaceID != "ORCH" {
		t.Errorf("persisted ParentWorkspaceID = %q, want %q", reloaded.ParentWorkspaceID, "ORCH")
	}
}

func TestLink_ComponentDep_SetsParentWhenEmpty(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	orch, err := workspace.NewWorkspace("ORCH", "ORCH", "/repo/orch")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	orch.WorkspaceType = workspace.TypeOrchestrator
	if err := repo.Save(context.Background(), orch); err != nil {
		t.Fatalf("Save(ORCH): %v", err)
	}
	svc := appworkspace.NewWorkspaceService(repo, &sgcDepRepoStub{})

	if _, err := svc.Link(context.Background(), "add", "ORCH", "COMP", "component", ""); err != nil {
		t.Fatalf("Link: %v", err)
	}

	reloaded, err := repo.FindByID(context.Background(), "COMP")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.ParentWorkspaceID != "ORCH" {
		t.Errorf("ParentWorkspaceID = %q, want %q (auto-set by Link)", reloaded.ParentWorkspaceID, "ORCH")
	}
}

func TestLink_ComponentDep_DoesNotOverwriteExistingParent(t *testing.T) {
	repo := newGetInfoRepo(t, "COMP", "/repo/comp")
	for _, id := range []string{"ORCH-1", "ORCH-2"} {
		orch, err := workspace.NewWorkspace(id, id, "/repo/"+id)
		if err != nil {
			t.Fatalf("NewWorkspace(%s): %v", id, err)
		}
		orch.WorkspaceType = workspace.TypeOrchestrator
		if err := repo.Save(context.Background(), orch); err != nil {
			t.Fatalf("Save(%s): %v", id, err)
		}
	}
	comp, err := repo.FindByID(context.Background(), "COMP")
	if err != nil {
		t.Fatalf("FindByID(COMP): %v", err)
	}
	comp.SetParent("ORCH-1")
	if err := repo.Save(context.Background(), comp); err != nil {
		t.Fatalf("Save(COMP): %v", err)
	}
	svc := appworkspace.NewWorkspaceService(repo, &sgcDepRepoStub{})

	if _, err := svc.Link(context.Background(), "add", "ORCH-2", "COMP", "component", ""); err != nil {
		t.Fatalf("Link: %v", err)
	}

	reloaded, err := repo.FindByID(context.Background(), "COMP")
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if reloaded.ParentWorkspaceID != "ORCH-1" {
		t.Errorf("ParentWorkspaceID = %q, want unchanged %q (Link must not overwrite an existing parent)", reloaded.ParentWorkspaceID, "ORCH-1")
	}
}
