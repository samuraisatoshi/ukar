package syshttp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apppty "github.com/samuraisatoshi/ukar/internal/app/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/pty"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
)

// fakeAsyncBashRepo is a minimal in-memory pty.AsyncBashJobRepo for exercising
// the workspace_id resolution fix (CD-BASH-ASYNC-WS-MISMATCH).
type fakeAsyncBashRepo struct {
	jobs map[string]pty.AsyncBashJob
}

func newFakeAsyncBashRepo() *fakeAsyncBashRepo {
	return &fakeAsyncBashRepo{jobs: map[string]pty.AsyncBashJob{}}
}

func (r *fakeAsyncBashRepo) Save(job pty.AsyncBashJob) error {
	r.jobs[job.JobID] = job
	return nil
}
func (r *fakeAsyncBashRepo) FindByID(jobID string) (pty.AsyncBashJob, error) {
	j, ok := r.jobs[jobID]
	if !ok {
		return pty.AsyncBashJob{}, pty.ErrAsyncJobNotFound
	}
	return j, nil
}
func (r *fakeAsyncBashRepo) UpdateStatus(jobID string, status pty.AsyncJobStatus, exitCode *int, finishedAt *time.Time) error {
	j := r.jobs[jobID]
	j.Status = status
	j.ExitCode = exitCode
	j.FinishedAt = finishedAt
	r.jobs[jobID] = j
	return nil
}
func (r *fakeAsyncBashRepo) UpdatePID(jobID string, pid int) error {
	j := r.jobs[jobID]
	j.PID = pid
	r.jobs[jobID] = j
	return nil
}
func (r *fakeAsyncBashRepo) ListByWorkspace(workspaceID string, limit int) ([]pty.AsyncBashJob, error) {
	var out []pty.AsyncBashJob
	for _, j := range r.jobs {
		if j.WorkspaceID == workspaceID {
			out = append(out, j)
		}
	}
	return out, nil
}
func (r *fakeAsyncBashRepo) DeleteExpired() (int64, error) { return 0, nil }

func newTestAsyncBashHandlers(repo pty.AsyncBashJobRepo) *syshttp.AsyncBashHandlers {
	return syshttp.NewAsyncBashHandlers(apppty.NewAsyncBashService(repo), "")
}

func doAsyncBash(t *testing.T, h *syshttp.AsyncBashHandlers, path string, body map[string]any, header string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	if header != "" {
		req.Header.Set("X-Ukar-Workspace", header)
	}
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// --- system.bash-status ---

// TestHandleStatus_ExplicitWorkspaceID_MatchesSubmit_Returns200 reproduces and
// verifies the fix for the reported defect: a caller passing the exact
// workspace_id used at submit time can poll successfully even when the
// session's X-Ukar-Workspace header resolves to something else entirely.
func TestHandleStatus_ExplicitWorkspaceID_MatchesSubmit_Returns200(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-1", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-status", map[string]any{"job_id": "job-1", "workspace_id": "WS-A"}, "WS-DIFFERENT-FROM-SUBMIT")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (explicit workspace_id must override a divergent header); body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleStatus_ExplicitWorkspaceID_MismatchesSubmit_Returns404: isolation
// is preserved when the caller explicitly supplies the wrong workspace_id.
func TestHandleStatus_ExplicitWorkspaceID_MismatchesSubmit_Returns404(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-2", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-status", map[string]any{"job_id": "job-2", "workspace_id": "WS-B"}, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (isolation must reject an explicit mismatched workspace_id); body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleStatus_NoWorkspaceID_HeaderMatches_Returns200: legacy behavior —
// omitting workspace_id falls back to the header, unchanged.
func TestHandleStatus_NoWorkspaceID_HeaderMatches_Returns200(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-3", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-status", map[string]any{"job_id": "job-3"}, "WS-A")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (legacy header-matches path must be unchanged); body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandleStatus_NoWorkspaceID_HeaderMismatches_Returns404: legacy
// isolation behavior preserved — this is NOT a regression, it is the
// documented (if ergonomically sharp) prior behavior.
func TestHandleStatus_NoWorkspaceID_HeaderMismatches_Returns404(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-4", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-status", map[string]any{"job_id": "job-4"}, "WS-B")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (legacy header-mismatch isolation must still hold); body=%s", rec.Code, rec.Body.String())
	}
}

// --- system.bash-output ---

func TestHandleOutput_ExplicitWorkspaceID_MatchesSubmit_Returns200(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-5", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone, LogPath: "/nonexistent-log-path"}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-output", map[string]any{"job_id": "job-5", "workspace_id": "WS-A"}, "WS-DIFFERENT-FROM-SUBMIT")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleOutput_ExplicitWorkspaceID_MismatchesSubmit_Returns404(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-6", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusDone, LogPath: "/nonexistent-log-path"}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-output", map[string]any{"job_id": "job-6", "workspace_id": "WS-B"}, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

// --- system.bash-cancel ---

func TestHandleCancel_ExplicitWorkspaceID_MatchesSubmit_Cancels(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-7", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusRunning}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-cancel", map[string]any{"job_ids": []string{"job-7"}, "workspace_id": "WS-A"}, "WS-DIFFERENT-FROM-SUBMIT")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Cancelled []string `json:"cancelled"`
		NotFound  []string `json:"not_found"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Cancelled) != 1 || got.Cancelled[0] != "job-7" {
		t.Errorf("cancelled = %v, want [job-7] (explicit workspace_id must override a divergent header)", got.Cancelled)
	}
}

func TestHandleCancel_ExplicitWorkspaceID_MismatchesSubmit_NotFound(t *testing.T) {
	repo := newFakeAsyncBashRepo()
	if err := repo.Save(pty.AsyncBashJob{JobID: "job-8", WorkspaceID: "WS-A", Status: pty.AsyncJobStatusRunning}); err != nil {
		t.Fatal(err)
	}
	h := newTestAsyncBashHandlers(repo)

	rec := doAsyncBash(t, h, "/tools/workspace.bash-cancel", map[string]any{"job_ids": []string{"job-8"}, "workspace_id": "WS-B"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (cancel reports per-id, not a blanket error); body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Cancelled []string `json:"cancelled"`
		NotFound  []string `json:"not_found"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.NotFound) != 1 || got.NotFound[0] != "job-8" {
		t.Errorf("not_found = %v, want [job-8] (isolation must reject an explicit mismatched workspace_id)", got.NotFound)
	}
	if len(got.Cancelled) != 0 {
		t.Errorf("cancelled = %v, want empty", got.Cancelled)
	}
}
