package kbhttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
)

type memSVRepo struct {
	rows []kanban.StackVerdict
}

func (m *memSVRepo) Save(_ context.Context, v kanban.StackVerdict) error {
	m.rows = append(m.rows, v)
	return nil
}

func (m *memSVRepo) LatestByPatchIDs(_ context.Context, ws string, patchIDs []string) (map[string]kanban.StackVerdict, error) {
	want := make(map[string]bool, len(patchIDs))
	for _, p := range patchIDs {
		want[p] = true
	}
	out := make(map[string]kanban.StackVerdict)
	for _, r := range m.rows {
		if r.WorkspaceID == ws && want[r.PatchID] {
			out[r.PatchID] = r
		}
	}
	return out, nil
}

type stubSVReader struct {
	commits []kanban.StackCommit
}

func (s stubSVReader) ListCommits(_ context.Context, _, _, _ string) ([]kanban.StackCommit, error) {
	return s.commits, nil
}

func TestStackVerdictHandlers(t *testing.T) {
	svc := kbapp.NewStackVerdictService(&memSVRepo{}, stubSVReader{
		commits: []kanban.StackCommit{{SHA: "c1", PatchID: "p1", Subject: "first"}},
	})
	mux := http.NewServeMux()
	kbhttp.NewStackVerdictHandlers(svc).Register(mux)

	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Ukar-Workspace", "ukar")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Self-verification rejected with 422.
	if rec := post("/tools/kanban.patch-verdict-record",
		`{"commit_sha":"c1","patch_id":"p1","author_id":"a","judge_id":"A","verdict":"PASS","live_proof":"ok"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("self-verify = %d, want 422 body=%s", rec.Code, rec.Body.String())
	}

	// PASS without live_proof rejected with 422.
	if rec := post("/tools/kanban.patch-verdict-record",
		`{"commit_sha":"c1","patch_id":"p1","author_id":"a","judge_id":"j","verdict":"PASS","live_proof":""}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing live_proof = %d, want 422 body=%s", rec.Code, rec.Body.String())
	}

	// Valid independent verdict accepted with slim {ack,id,patch_id,verdict}.
	okRec := post("/tools/kanban.patch-verdict-record",
		`{"card_id":"CD-HOS-02","commit_sha":"c1","patch_id":"p1","author_id":"a","judge_id":"j","verdict":"PASS","live_proof":"probe ok"}`)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"ack":true`) {
		t.Fatalf("valid record = %d body=%s", okRec.Code, okRec.Body.String())
	}

	// Stack verify returns ready_to_land=true even when head is omitted.
	verRec := post("/tools/kanban.stack-verify", `{"base":"v1.1.0"}`)
	if verRec.Code != http.StatusOK {
		t.Fatalf("stack-verify = %d body=%s", verRec.Code, verRec.Body.String())
	}
	var eval kanban.StackEvaluation
	if err := json.Unmarshal(verRec.Body.Bytes(), &eval); err != nil {
		t.Fatal(err)
	}
	if !eval.ReadyToLand || eval.VerifiedContiguous != 1 || eval.Head != "HEAD" {
		t.Fatalf("unexpected eval: %+v", eval)
	}

	// repo_dir escaping REPO_ROOT is rejected with 403.
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	linkPath := filepath.Join(rootDir, "escape")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REPO_ROOT", rootDir)
	escRec := post("/tools/kanban.stack-verify", `{"base":"v1.1.0","repo_dir":"/tmp"}`)
	if escRec.Code != http.StatusForbidden {
		t.Fatalf("escaped repo_dir = %d, want 403 body=%s", escRec.Code, escRec.Body.String())
	}
	symRec := post("/tools/kanban.stack-verify", `{"base":"v1.1.0","repo_dir":"escape"}`)
	if symRec.Code != http.StatusForbidden {
		t.Fatalf("symlink escaped repo_dir = %d, want 403 body=%s", symRec.Code, symRec.Body.String())
	}
	nestedSymRec := post("/tools/kanban.stack-verify", `{"base":"v1.1.0","repo_dir":"escape/missing/nested"}`)
	if nestedSymRec.Code != http.StatusForbidden {
		t.Fatalf("nested symlink escaped repo_dir = %d, want 403 body=%s", nestedSymRec.Code, nestedSymRec.Body.String())
	}
}
