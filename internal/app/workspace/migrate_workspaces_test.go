package workspace_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ── in-memory stubs ───────────────────────────────────────────────────────────

type stubWSRepo struct {
	byID  map[string]*workspace.Workspace
	byDir map[string]*workspace.Workspace
}

func newStubWSRepo() *stubWSRepo {
	return &stubWSRepo{
		byID:  make(map[string]*workspace.Workspace),
		byDir: make(map[string]*workspace.Workspace),
	}
}

func (r *stubWSRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return w, nil
}

func (r *stubWSRepo) FindByDirectory(_ context.Context, dir string) (*workspace.Workspace, error) {
	w, ok := r.byDir[dir]
	if !ok {
		return nil, errors.New("not found")
	}
	return w, nil
}

func (r *stubWSRepo) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	out := make([]*workspace.Workspace, 0, len(r.byID))
	for _, w := range r.byID {
		out = append(out, w)
	}
	return out, nil
}

func (r *stubWSRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.byID[w.ID.String()] = w
	r.byDir[w.Directory] = w
	return nil
}

func (r *stubWSRepo) Delete(_ context.Context, id string) error {
	w, ok := r.byID[id]
	if !ok {
		return nil
	}
	delete(r.byDir, w.Directory)
	delete(r.byID, id)
	return nil
}
func (r *stubWSRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}

func (r *stubWSRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (r *stubWSRepo) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *stubWSRepo) Search(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}

type stubDepRepo struct {
	deps []workspace.WorkspaceDep
}

func (r *stubDepRepo) FindDeps(_ context.Context, sourceID string) ([]workspace.WorkspaceDep, error) {
	var out []workspace.WorkspaceDep
	for _, d := range r.deps {
		if d.SourceID == sourceID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (r *stubDepRepo) FindDependents(_ context.Context, targetID string) ([]workspace.WorkspaceDep, error) {
	var out []workspace.WorkspaceDep
	for _, d := range r.deps {
		if d.TargetID == targetID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (r *stubDepRepo) SaveDep(_ context.Context, dep workspace.WorkspaceDep) error {
	r.deps = append(r.deps, dep)
	return nil
}

func (r *stubDepRepo) DeleteDep(_ context.Context, src, tgt string) error {
	next := r.deps[:0]
	for _, d := range r.deps {
		if d.SourceID != src || d.TargetID != tgt {
			next = append(next, d)
		}
	}
	r.deps = next
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func writeMarker(t *testing.T, dir string) {
	t.Helper()
	cfgDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(cfgDir, "ukar.yaml")
	if err := os.WriteFile(f, []byte("# marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ── tests ─────────────────────────────────────────────────────────────────────

// TestWalkAndRegister_NewWorkspace verifies a fresh directory is registered.
func TestWalkAndRegister_NewWorkspace(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "my-service")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMarker(t, wsDir)

	repo := newStubWSRepo()
	svc := appworkspace.NewWorkspaceMigrateService(repo, &stubDepRepo{})

	report, err := svc.WalkAndRegister(context.Background(), appworkspace.MigrateOptions{Root: root})
	if err != nil {
		t.Fatalf("WalkAndRegister: %v", err)
	}
	if report.Registered != 1 {
		t.Errorf("want 1 registered, got %d", report.Registered)
	}
	if report.Updated != 0 {
		t.Errorf("want 0 updated, got %d", report.Updated)
	}
	if len(repo.byDir) != 1 {
		t.Errorf("want 1 workspace in repo, got %d", len(repo.byDir))
	}
}

// TestWalkAndRegister_IdempotentRerun verifies re-run updates but does not duplicate.
func TestWalkAndRegister_IdempotentRerun(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "existing-ws")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMarker(t, wsDir)

	repo := newStubWSRepo()
	svc := appworkspace.NewWorkspaceMigrateService(repo, &stubDepRepo{})
	ctx := context.Background()

	// First run — registers
	r1, err := svc.WalkAndRegister(ctx, appworkspace.MigrateOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Registered != 1 {
		t.Errorf("first run: want registered=1, got %d", r1.Registered)
	}

	// Second run — should update, not add a duplicate
	r2, err := svc.WalkAndRegister(ctx, appworkspace.MigrateOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Registered != 0 {
		t.Errorf("second run: want registered=0, got %d", r2.Registered)
	}
	if r2.Updated != 1 {
		t.Errorf("second run: want updated=1, got %d", r2.Updated)
	}
	if len(repo.byDir) != 1 {
		t.Errorf("want exactly 1 workspace in repo after re-run, got %d", len(repo.byDir))
	}
}

// TestWalkAndRegister_MonoRepoWithComponents verifies orchestrator→component linking.
func TestWalkAndRegister_MonoRepoWithComponents(t *testing.T) {
	// Directory layout:
	//   root/orchestrator/         ← workspace with 3 components
	//   root/orchestrator/svc-a/
	//   root/orchestrator/svc-b/
	//   root/orchestrator/svc-c/
	root := t.TempDir()
	orch := filepath.Join(root, "orchestrator")
	svcA := filepath.Join(orch, "svc-a")
	svcB := filepath.Join(orch, "svc-b")
	svcC := filepath.Join(orch, "svc-c")

	for _, d := range []string{orch, svcA, svcB, svcC} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeMarker(t, d)
	}

	repo := newStubWSRepo()
	depRepo := &stubDepRepo{}
	svc := appworkspace.NewWorkspaceMigrateService(repo, depRepo)

	report, err := svc.WalkAndRegister(context.Background(), appworkspace.MigrateOptions{Root: root})
	if err != nil {
		t.Fatalf("WalkAndRegister: %v", err)
	}

	if report.Registered != 4 {
		t.Errorf("want 4 registered (orch+3), got %d", report.Registered)
	}
	// 3 components link to orchestrator
	if report.LinksAdded != 3 {
		t.Errorf("want 3 links (orch→svcA, orch→svcB, orch→svcC), got %d", report.LinksAdded)
	}
	if len(report.Failures) != 0 {
		t.Errorf("want 0 failures, got %v", report.Failures)
	}

	// Verify ParentWorkspaceID is set on each component workspace.
	orchWS := repo.byDir[orch]
	if orchWS == nil {
		t.Fatal("orchestrator workspace not found in repo")
	}
	for _, dir := range []string{svcA, svcB, svcC} {
		w := repo.byDir[dir]
		if w == nil {
			t.Fatalf("component workspace %s not found in repo", dir)
		}
		if w.ParentWorkspaceID != orchWS.ID.String() {
			t.Errorf("%s: want ParentWorkspaceID=%q, got %q", dir, orchWS.ID, w.ParentWorkspaceID)
		}
	}
}

// TestWalkAndRegister_DryRun verifies nothing is written in dry-run mode.
func TestWalkAndRegister_DryRun(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "dry-ws")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMarker(t, wsDir)

	repo := newStubWSRepo()
	depRepo := &stubDepRepo{}
	svc := appworkspace.NewWorkspaceMigrateService(repo, depRepo)

	report, err := svc.WalkAndRegister(context.Background(), appworkspace.MigrateOptions{Root: root, DryRun: true})
	if err != nil {
		t.Fatalf("WalkAndRegister dry-run: %v", err)
	}
	if report.Registered != 1 {
		t.Errorf("dry-run: want registered=1 (counted but not written), got %d", report.Registered)
	}
	if len(repo.byDir) != 0 {
		t.Errorf("dry-run: want empty repo, got %d entries", len(repo.byDir))
	}
}
