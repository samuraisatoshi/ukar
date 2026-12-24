package vaulthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	vaultdedup "github.com/samuraisatoshi/ukar/internal/app/vaultdedup"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

type fakeDedupJobs struct {
	startView                  vaultdedup.DedupJobView
	startCreated               bool
	statusView                 vaultdedup.DedupJobView
	statusOK                   bool
	cancelView                 vaultdedup.DedupJobView
	cancelOK                   bool
	lastJobID, lastWorkspaceID string
	lastJudgeConcurrency       int
	lastCancelJobID            string
}

func (f *fakeDedupJobs) Start(_ context.Context, _ string, judgeConcurrency int) (vaultdedup.DedupJobView, bool) {
	f.lastJudgeConcurrency = judgeConcurrency
	return f.startView, f.startCreated
}

func (f *fakeDedupJobs) Status(jobID, workspaceID string) (vaultdedup.DedupJobView, bool) {
	f.lastJobID, f.lastWorkspaceID = jobID, workspaceID
	return f.statusView, f.statusOK
}

func (f *fakeDedupJobs) Cancel(jobID string) (vaultdedup.DedupJobView, bool) {
	f.lastCancelJobID = jobID
	return f.cancelView, f.cancelOK
}

type fakeRawIO struct {
	content  map[string]string
	writes   map[string]string
	readErr  error
	writeErr error
}

func (f *fakeRawIO) ReadRaw(cmd vault.ReadRawCmd) (string, error) {
	if f.readErr != nil {
		return "", f.readErr
	}
	return f.content[cmd.Path], nil
}

func (f *fakeRawIO) WriteRaw(cmd vault.WriteRawCmd) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	if f.writes == nil {
		f.writes = map[string]string{}
	}
	f.writes[cmd.Path] = cmd.Content
	return nil
}

type fakeBackup struct {
	commits    []string
	errForPath map[string]error
}

func (f *fakeBackup) CommitBackup(_ context.Context, docRelPath, _ string) error {
	if f.errForPath != nil {
		if err, ok := f.errForPath[docRelPath]; ok {
			return err
		}
	}
	f.commits = append(f.commits, docRelPath)
	return nil
}

func doDedupJSON(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/tools/vault.dedup-x", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

func TestHandleAsync_MissingWorkspaceID_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestHandleAsync_Success_202(t *testing.T) {
	jobs := &fakeDedupJobs{
		startView:    vaultdedup.DedupJobView{JobID: "job-1", WorkspaceID: "WS1"},
		startCreated: true,
	}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", w.Code, w.Body.String())
	}
	var resp vaultDedupAsyncResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Status != "started" || resp.JobID != "job-1" {
		t.Fatalf("resp = %+v, want status=started job_id=job-1", resp)
	}
}

func TestHandleAsync_AlreadyRunning_ReportsRunning(t *testing.T) {
	jobs := &fakeDedupJobs{
		startView:    vaultdedup.DedupJobView{JobID: "job-1", WorkspaceID: "WS1"},
		startCreated: false,
	}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1"}`)
	var resp vaultDedupAsyncResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Status != "running" {
		t.Fatalf("status field = %q, want %q", resp.Status, "running")
	}
}

func TestHandleStatus_MissingBothIDs_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleStatus, `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestHandleStatus_NotFound_404(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{statusOK: false}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleStatus, `{"job_id":"nope"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestHandleStatus_Success_ReturnsProposalsAndProgress(t *testing.T) {
	jobs := &fakeDedupJobs{
		statusOK: true,
		statusView: vaultdedup.DedupJobView{
			JobID: "job-1", WorkspaceID: "WS1", Status: vaultdedup.DedupJobDone,
			Progress:  vaultdedup.DedupJobProgress{ChunksScanned: 10, DocsScanned: 4},
			Proposals: []vaultdedup.DedupProposal{{DocA: "doc:a", DocB: "doc:b", AcaoSugerida: vaultdedup.ActionDrop}},
		},
	}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleStatus, `{"job_id":"job-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var resp vaultDedupStatusResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Progress.ChunksScanned != 10 || len(resp.Proposals) != 1 {
		t.Fatalf("resp = %+v, want progress.chunks_scanned=10 and 1 proposal", resp)
	}
}

func TestHandleApply_MissingJobID_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleApply, `{"confirm":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestHandleApply_ConfirmFalse_422(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":false}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", w.Code)
	}
}

func TestHandleApply_JobNotFound_404(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{statusOK: false}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleApply, `{"job_id":"nope","confirm":true}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestHandleApply_DropAction_BacksUpThenWritesTombstone(t *testing.T) {
	jobs := &fakeDedupJobs{statusOK: true, statusView: vaultdedup.DedupJobView{
		JobID: "job-1",
		Proposals: []vaultdedup.DedupProposal{{
			DocA: "doc:a", DocB: "doc:b", SourceA: "a.md", SourceB: "b.md",
			AcaoSugerida: vaultdedup.ActionDrop,
		}},
	}}
	rawIO := &fakeRawIO{}
	backup := &fakeBackup{}
	h := NewVaultDedupHandlers(jobs, rawIO, backup)

	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	var resp vaultDedupApplyResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Applied != 1 || resp.Skipped != 0 {
		t.Fatalf("resp = %+v, want applied=1 skipped=0", resp)
	}
	if len(backup.commits) != 1 || backup.commits[0] != "b.md" {
		t.Fatalf("backup.commits = %v, want exactly [\"b.md\"]", backup.commits)
	}
	if !strings.Contains(rawIO.writes["b.md"], "a.md") {
		t.Fatalf("tombstone for b.md = %q, want it to reference a.md", rawIO.writes["b.md"])
	}
	if _, wrote := rawIO.writes["a.md"]; wrote {
		t.Fatalf("a.md must not be touched by a drop action")
	}
}

func TestHandleApply_MergeAction_BacksUpBothAndMergesContent(t *testing.T) {
	jobs := &fakeDedupJobs{statusOK: true, statusView: vaultdedup.DedupJobView{
		JobID: "job-1",
		Proposals: []vaultdedup.DedupProposal{{
			DocA: "doc:a", DocB: "doc:b", SourceA: "a.md", SourceB: "b.md",
			AcaoSugerida: vaultdedup.ActionMerge,
		}},
	}}
	rawIO := &fakeRawIO{content: map[string]string{"a.md": "conteudo A", "b.md": "conteudo B"}}
	backup := &fakeBackup{}
	h := NewVaultDedupHandlers(jobs, rawIO, backup)

	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}

	if len(backup.commits) != 2 || backup.commits[0] != "a.md" || backup.commits[1] != "b.md" {
		t.Fatalf("backup.commits = %v, want [a.md, b.md] in that order (A backed up before merge write, B before tombstone)", backup.commits)
	}
	if !strings.Contains(rawIO.writes["a.md"], "conteudo A") || !strings.Contains(rawIO.writes["a.md"], "conteudo B") {
		t.Fatalf("merged a.md = %q, want it to contain both original contents", rawIO.writes["a.md"])
	}
	if !strings.Contains(rawIO.writes["b.md"], "a.md") {
		t.Fatalf("tombstone for b.md = %q, want it to reference a.md", rawIO.writes["b.md"])
	}
}

func TestHandleApply_KeepAndNeedsJudgment_Skipped(t *testing.T) {
	jobs := &fakeDedupJobs{statusOK: true, statusView: vaultdedup.DedupJobView{
		JobID: "job-1",
		Proposals: []vaultdedup.DedupProposal{
			{DocA: "doc:a", DocB: "doc:b", SourceA: "a.md", SourceB: "b.md", AcaoSugerida: vaultdedup.ActionKeep},
			{DocA: "doc:c", DocB: "doc:d", SourceA: "c.md", SourceB: "d.md", NeedsJudgment: true},
		},
	}}
	rawIO := &fakeRawIO{}
	backup := &fakeBackup{}
	h := NewVaultDedupHandlers(jobs, rawIO, backup)

	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":true}`)
	var resp vaultDedupApplyResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Applied != 0 || resp.Skipped != 2 {
		t.Fatalf("resp = %+v, want applied=0 skipped=2", resp)
	}
	if len(backup.commits) != 0 || len(rawIO.writes) != 0 {
		t.Fatalf("keep/needs_judgment proposals must never touch backup or files: commits=%v writes=%v", backup.commits, rawIO.writes)
	}
}

func TestHandleApply_MissingSourcePaths_Skipped(t *testing.T) {
	jobs := &fakeDedupJobs{statusOK: true, statusView: vaultdedup.DedupJobView{
		JobID: "job-1",
		Proposals: []vaultdedup.DedupProposal{
			{DocA: "doc:a", DocB: "doc:b", AcaoSugerida: vaultdedup.ActionDrop}, // no SourceA/SourceB
		},
	}}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":true}`)
	var resp vaultDedupApplyResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Skipped != 1 || resp.Applied != 0 {
		t.Fatalf("resp = %+v, want skipped=1 applied=0 when source paths are unresolved", resp)
	}
}

func TestHandleApply_BackupErrorForOnePath_OnlyThatResultErrors(t *testing.T) {
	jobs := &fakeDedupJobs{statusOK: true, statusView: vaultdedup.DedupJobView{
		JobID: "job-1",
		Proposals: []vaultdedup.DedupProposal{
			{DocA: "doc:a", DocB: "doc:b", SourceA: "a.md", SourceB: "b.md", AcaoSugerida: vaultdedup.ActionDrop},
			{DocA: "doc:c", DocB: "doc:d", SourceA: "c.md", SourceB: "d.md", AcaoSugerida: vaultdedup.ActionDrop},
		},
	}}
	rawIO := &fakeRawIO{}
	backup := &fakeBackup{errForPath: map[string]error{"b.md": errors.New("git: repo locked")}}
	h := NewVaultDedupHandlers(jobs, rawIO, backup)

	w := doDedupJSON(h.handleApply, `{"job_id":"job-1","confirm":true}`)
	var resp vaultDedupApplyResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Applied != 1 {
		t.Fatalf("applied = %d, want 1 (the second proposal must still succeed)", resp.Applied)
	}
	var sawError bool
	for _, r := range resp.Results {
		if r.DocB == "doc:b" {
			if r.Status != "error" || r.Error == "" {
				t.Fatalf("result for doc:b = %+v, want status=error with a message", r)
			}
			sawError = true
		}
	}
	if !sawError {
		t.Fatalf("expected a result entry for doc:b")
	}
	if _, wrote := rawIO.writes["b.md"]; wrote {
		t.Fatalf("b.md must not be written when its backup failed")
	}
}

func TestHandleAsync_JudgeConcurrencyTooLow_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1","judge_concurrency":0}`)
	// 0 means "omitted" (uses the default), so this must NOT be rejected —
	// distinct from an explicit out-of-range value like -1 below.
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (judge_concurrency=0 means omitted): %s", w.Code, w.Body.String())
	}
}

func TestHandleAsync_JudgeConcurrencyNegative_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1","judge_concurrency":-1}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for judge_concurrency=-1", w.Code)
	}
}

func TestHandleAsync_JudgeConcurrencyOverMax_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1","judge_concurrency":9}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for judge_concurrency=9 (max is 8)", w.Code)
	}
}

func TestHandleAsync_JudgeConcurrencyValid_PassedThrough(t *testing.T) {
	jobs := &fakeDedupJobs{startView: vaultdedup.DedupJobView{JobID: "job-1"}, startCreated: true}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleAsync, `{"workspace_id":"WS1","judge_concurrency":5}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", w.Code, w.Body.String())
	}
	if jobs.lastJudgeConcurrency != 5 {
		t.Fatalf("judge_concurrency passed to Start() = %d, want 5", jobs.lastJudgeConcurrency)
	}
}

func TestHandleCancel_MissingJobID_400(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleCancel, `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestHandleCancel_NotFound_404(t *testing.T) {
	h := NewVaultDedupHandlers(&fakeDedupJobs{cancelOK: false}, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleCancel, `{"job_id":"nope"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestHandleCancel_Success_PreservesProgressAndProposals(t *testing.T) {
	jobs := &fakeDedupJobs{
		cancelOK: true,
		cancelView: vaultdedup.DedupJobView{
			JobID: "job-1", WorkspaceID: "WS1", Status: vaultdedup.DedupJobCancelled,
			Progress:  vaultdedup.DedupJobProgress{ChunksScanned: 7, DocsScanned: 3},
			Proposals: []vaultdedup.DedupProposal{{DocA: "doc:a", DocB: "doc:b"}},
		},
	}
	h := NewVaultDedupHandlers(jobs, &fakeRawIO{}, &fakeBackup{})
	w := doDedupJSON(h.handleCancel, `{"job_id":"job-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if jobs.lastCancelJobID != "job-1" {
		t.Fatalf("Cancel() called with job_id = %q, want job-1", jobs.lastCancelJobID)
	}

	var resp vaultDedupStatusResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Status != string(vaultdedup.DedupJobCancelled) {
		t.Fatalf("status = %q, want %q", resp.Status, vaultdedup.DedupJobCancelled)
	}
	if resp.Progress.ChunksScanned != 7 || len(resp.Proposals) != 1 {
		t.Fatalf("resp = %+v, want progress.chunks_scanned=7 and 1 proposal preserved", resp)
	}
}
