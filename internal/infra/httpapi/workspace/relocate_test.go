package wshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

type relocateHTTPFakeRepo struct {
	gitRootFakeRepo
}

func newRelocateHTTPFakeRepo() *relocateHTTPFakeRepo {
	return &relocateHTTPFakeRepo{gitRootFakeRepo: *newGitRootFakeRepo()}
}

func (r *relocateHTTPFakeRepo) FindByDirectory(_ context.Context, dir string) (*workspace.Workspace, error) {
	for _, w := range r.byID {
		if filepath.Clean(w.Directory) == filepath.Clean(dir) {
			return w, nil
		}
	}
	return nil, workspace.ErrNotFound
}

func doRelocate(t *testing.T, h *wshttp.WorkspaceHandlers, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/tools/workspace.relocate", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleRelocate_HappyPathAndConflict(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	otherDir := t.TempDir()
	initGitRootRepoDir(t, newDir)

	repo := newRelocateHTTPFakeRepo()
	_ = repo.Save(context.Background(), &workspace.Workspace{
		ID:              workspace.MustWorkspaceID("WS-REL"),
		Name:            "WS-REL",
		Directory:       oldDir,
		GitRoot:         oldDir,
		VaultRel:        "vault",
		PrimaryLanguage: "rust",
		Metadata:        map[string]any{"k": "v"},
	})
	_ = repo.Save(context.Background(), &workspace.Workspace{
		ID:        workspace.MustWorkspaceID("WS-OTHER"),
		Name:      "WS-OTHER",
		Directory: otherDir,
	})
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)

	rec := doRelocate(t, h, map[string]any{"id": "WS-REL", "directory": newDir})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200 body=%s", rec.Code, rec.Body.String())
	}
	got := repo.byID["WS-REL"]
	if got.Directory != filepath.Clean(newDir) || got.GitRoot != filepath.Clean(newDir) || got.VaultRel != "vault" || got.Metadata["k"] != "v" {
		t.Fatalf("unexpected relocated workspace: %+v", got)
	}

	conflict := doRelocate(t, h, map[string]any{"id": "WS-REL", "directory": otherDir})
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d want 409 body=%s", conflict.Code, conflict.Body.String())
	}
}

func TestHandleUpdate_WithDirectoryRelocates(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	repo := newRelocateHTTPFakeRepo()
	_ = repo.Save(context.Background(), &workspace.Workspace{
		ID:        workspace.MustWorkspaceID("WS-UPD-DIR"),
		Name:      "WS-UPD-DIR",
		Directory: oldDir,
		Metadata:  map[string]any{"keep": true},
	})
	h := wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(repo, nil), nil)
	rec := doUpdate(t, h, map[string]any{"id": "WS-UPD-DIR", "directory": newDir})
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d want 200 body=%s", rec.Code, rec.Body.String())
	}
	if repo.byID["WS-UPD-DIR"].Directory != filepath.Clean(newDir) || repo.byID["WS-UPD-DIR"].Metadata["keep"] != true {
		t.Fatalf("update directory failed: %+v", repo.byID["WS-UPD-DIR"])
	}
}
