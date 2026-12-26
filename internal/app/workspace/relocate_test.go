package workspace_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	appws "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type relocateFakeRepo struct {
	byID map[string]*workspace.Workspace
}

func newRelocateFakeRepo() *relocateFakeRepo {
	return &relocateFakeRepo{byID: map[string]*workspace.Workspace{}}
}

func (r *relocateFakeRepo) Save(_ context.Context, w *workspace.Workspace) error {
	cp := *w
	if w.Metadata != nil {
		cp.Metadata = map[string]any{}
		for k, v := range w.Metadata {
			cp.Metadata[k] = v
		}
	}
	if w.TechStack != nil {
		cp.TechStack = append([]string(nil), w.TechStack...)
	}
	r.byID[w.ID.String()] = &cp
	return nil
}

func (r *relocateFakeRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return w, nil
}

func (r *relocateFakeRepo) FindByDirectory(_ context.Context, dir string) (*workspace.Workspace, error) {
	for _, w := range r.byID {
		if filepath.Clean(w.Directory) == filepath.Clean(dir) {
			return w, nil
		}
	}
	return nil, workspace.ErrNotFound
}

func (r *relocateFakeRepo) FindByDirectoryPrefix(_ context.Context, absPath string) (*workspace.Workspace, error) {
	return r.FindByDirectory(context.Background(), absPath)
}

func (r *relocateFakeRepo) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	out := make([]*workspace.Workspace, 0, len(r.byID))
	for _, w := range r.byID {
		out = append(out, w)
	}
	return out, nil
}

func (r *relocateFakeRepo) Delete(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}

func (r *relocateFakeRepo) DeleteChecked(_ context.Context, id string, _ bool) (map[string]int, error) {
	delete(r.byID, id)
	return nil, nil
}

func (r *relocateFakeRepo) Search(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return r.List(context.Background(), "")
}

func (r *relocateFakeRepo) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func initGitDir(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", "-q", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v (%s)", dir, err, out)
	}
}

func TestRelocate_PreservesMetadataAndUpdatesGitRoot(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	initGitDir(t, newDir)

	repo := newRelocateFakeRepo()
	ws := &workspace.Workspace{
		ID:              workspace.MustWorkspaceID("tipiti"),
		Name:            "Tipiti",
		Directory:       oldDir,
		GitRoot:         oldDir,
		VaultRel:        "vault",
		PrimaryLanguage: "rust",
		TechStack:       []string{"rust", "libzstd"},
		Description:     "Pure Rust container",
		Metadata:        map[string]any{"version": "1.6.0", "card_policy": "v2"},
	}
	_ = repo.Save(context.Background(), ws)

	svc := appws.NewWorkspaceService(repo, nil)
	got, err := svc.Relocate(context.Background(), "tipiti", newDir, "")
	if err != nil {
		t.Fatalf("Relocate unexpected error: %v", err)
	}
	wantDir, _ := filepath.EvalSymlinks(newDir)
	if got.Directory != wantDir || got.GitRoot != wantDir {
		t.Fatalf("got dir=%q git_root=%q, want %q", got.Directory, got.GitRoot, wantDir)
	}
	if got.VaultRel != "vault" || got.PrimaryLanguage != "rust" || got.Metadata["version"] != "1.6.0" {
		t.Fatalf("metadata/fields not preserved: %+v", got)
	}
}

func TestRelocate_RejectsConflictAndInvalidDir(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	filePath := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := newRelocateFakeRepo()
	_ = repo.Save(context.Background(), &workspace.Workspace{ID: workspace.MustWorkspaceID("ws-a"), Name: "A", Directory: dirA})
	_ = repo.Save(context.Background(), &workspace.Workspace{ID: workspace.MustWorkspaceID("ws-b"), Name: "B", Directory: dirB})
	svc := appws.NewWorkspaceService(repo, nil)

	if _, err := svc.Relocate(context.Background(), "ws-a", dirB, ""); !errors.Is(err, appws.ErrDirectoryConflict) {
		t.Fatalf("want ErrDirectoryConflict, got %v", err)
	}
	if _, err := svc.Relocate(context.Background(), "ws-a", "relative/path", ""); err == nil {
		t.Fatal("expected error for relative directory")
	}
	if _, err := svc.Relocate(context.Background(), "ws-a", filePath, ""); err == nil {
		t.Fatal("expected error for non-directory path")
	}
	if _, err := svc.Relocate(context.Background(), "ws-a", filepath.Join(dirA, "missing"), ""); err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestRelocate_ClearsStaleGitRootWhenNewDirNotGit(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir() // not a git repo

	repo := newRelocateFakeRepo()
	_ = repo.Save(context.Background(), &workspace.Workspace{
		ID:        workspace.MustWorkspaceID("ws-nogit"),
		Name:      "NoGit",
		Directory: oldDir,
		GitRoot:   oldDir,
	})
	svc := appws.NewWorkspaceService(repo, nil)
	got, err := svc.Relocate(context.Background(), "ws-nogit", newDir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.GitRoot != "" {
		t.Fatalf("want cleared GitRoot when new dir is not a git repo, got %q", got.GitRoot)
	}
}

func TestRegister_IdempotentPreservesExistingMetadata(t *testing.T) {
	dir := t.TempDir()
	repo := newRelocateFakeRepo()
	_ = repo.Save(context.Background(), &workspace.Workspace{
		ID:              workspace.MustWorkspaceID("tipiti"),
		Name:            "Tipiti",
		Directory:       dir,
		VaultRel:        "vault",
		PrimaryLanguage: "rust",
		TechStack:       []string{"rust"},
		Description:     "Keep me",
		Metadata:        map[string]any{"version": "1.6.0", "card_policy": "v2"},
	})
	svc := appws.NewWorkspaceService(repo, nil)
	got, err := svc.Register(context.Background(), "tipiti", "Tipiti", dir)
	if err != nil {
		t.Fatalf("Register unexpected error: %v", err)
	}
	if got.VaultRel != "vault" || got.PrimaryLanguage != "rust" || got.Description != "Keep me" || got.Metadata["version"] != "1.6.0" {
		t.Fatalf("Register wiped existing fields: %+v", got)
	}
}
