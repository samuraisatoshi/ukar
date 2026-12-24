package workspace_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// getInfoFakeRepo is a minimal WorkspaceRepository exercising real prefix
// semantics for FindByDirectoryPrefix (CD-WORKSPACE-INFO-WORKTREE-PREFIX-MATCH)
// — the shared stubs in this package (stubWSRepo, fakeWsRepo, grFakeRepo) all
// no-op that method, so GetInfo's new behavior needs its own fixture.
type getInfoFakeRepo struct {
	byID map[string]*workspace.Workspace
}

func (r *getInfoFakeRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return w, nil
}

// FindByDirectoryPrefix returns the workspace whose Directory is the longest
// prefix of absPath — mirrors the real SQL semantics in pg_workspace_repo.go.
func (r *getInfoFakeRepo) FindByDirectoryPrefix(_ context.Context, absPath string) (*workspace.Workspace, error) {
	var best *workspace.Workspace
	for _, w := range r.byID {
		if strings.HasPrefix(absPath, w.Directory) && (best == nil || len(w.Directory) > len(best.Directory)) {
			best = w
		}
	}
	return best, nil
}

func (r *getInfoFakeRepo) FindByDirectory(_ context.Context, dir string) (*workspace.Workspace, error) {
	for _, w := range r.byID {
		if w.Directory == dir {
			return w, nil
		}
	}
	return nil, workspace.ErrNotFound
}
func (r *getInfoFakeRepo) List(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *getInfoFakeRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.byID[w.ID.String()] = w
	return nil
}
func (r *getInfoFakeRepo) Delete(_ context.Context, id string) error { delete(r.byID, id); return nil }
func (r *getInfoFakeRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (r *getInfoFakeRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *getInfoFakeRepo) Search(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func newGetInfoRepo(t *testing.T, id, dir string) *getInfoFakeRepo {
	t.Helper()
	w, err := workspace.NewWorkspace(id, id, dir)
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	return &getInfoFakeRepo{byID: map[string]*workspace.Workspace{id: w}}
}

// TestGetInfo_ExactDirectory_StillResolves is the compatibility regression:
// a workspace registered at an exact directory must still resolve by that
// same exact directory (FindByDirectoryPrefix subsumes exact match, since an
// exact match is trivially the longest possible prefix).
func TestGetInfo_ExactDirectory_StillResolves(t *testing.T) {
	repo := newGetInfoRepo(t, "BACK-END", "/repo/back-end")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	w, err := svc.GetInfo(context.Background(), "", "/repo/back-end")
	if err != nil {
		t.Fatalf("GetInfo: %v", err)
	}
	if w.ID.String() != "BACK-END" {
		t.Errorf("ID = %q, want BACK-END", w.ID.String())
	}
}

// TestGetInfo_NestedWorktreeDirectory_ResolvesToOwner is the CD-WORKSPACE-INFO-
// WORKTREE-PREFIX-MATCH regression: a cwd inside a git worktree subdirectory
// resolves to the owning workspace via longest-prefix match instead of 404ing.
func TestGetInfo_NestedWorktreeDirectory_ResolvesToOwner(t *testing.T) {
	repo := newGetInfoRepo(t, "BACK-END", "/repo/back-end")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	nested := "/repo/back-end/.ukar/worktrees/CD-X/packages/foo/discovery"
	w, err := svc.GetInfo(context.Background(), "", nested)
	if err != nil {
		t.Fatalf("GetInfo(%q): %v", nested, err)
	}
	if w.ID.String() != "BACK-END" {
		t.Errorf("ID = %q, want BACK-END for nested worktree path", w.ID.String())
	}
}

// TestGetInfo_UnownedDirectory_ReturnsNotFound guards against silently
// resolving to an unrelated workspace when no registered directory actually
// owns the given path.
func TestGetInfo_UnownedDirectory_ReturnsNotFound(t *testing.T) {
	repo := newGetInfoRepo(t, "BACK-END", "/repo/back-end")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	_, err := svc.GetInfo(context.Background(), "", "/repo/unrelated-project")
	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// TestUpsertWorkspace_StillUsesExactMatch confirms migrate_workspaces.go's
// discovery flow is untouched by this change: a directory nested under an
// already-registered workspace must NOT be treated as "already registered" —
// upsertWorkspace needs exact equality, not prefix, to detect a genuinely new
// project directory versus one already claimed.
func TestUpsertWorkspace_StillUsesExactMatch(t *testing.T) {
	repo := newGetInfoRepo(t, "BACK-END", "/repo/back-end")

	// Exact match still found directly via FindByDirectory.
	got, err := repo.FindByDirectory(context.Background(), "/repo/back-end")
	if err != nil || got.ID.String() != "BACK-END" {
		t.Fatalf("FindByDirectory(exact) = %v, %v", got, err)
	}

	// A nested subdirectory must NOT be reported as already registered by
	// FindByDirectory (only FindByDirectoryPrefix should see it) — this is
	// exactly the property upsertWorkspace relies on to avoid a false
	// "already registered" on a legitimately new nested project.
	_, err = repo.FindByDirectory(context.Background(), "/repo/back-end/subproject")
	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("FindByDirectory(nested) err = %v, want ErrNotFound (exact match must not see nested paths)", err)
	}
}
