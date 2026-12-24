package runbookapp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// fakeStore is an in-memory RunbookStore + RunAuditStore keyed by workspace+id.
type fakeStore struct {
	data       map[string]runbook.Runbook
	runs       []runbook.RunRecord
	pruneDirs  []string
	pruneCalls int
}

func newFakeStore() *fakeStore { return &fakeStore{data: map[string]runbook.Runbook{}} }

func (f *fakeStore) RecordRun(_ context.Context, rec runbook.RunRecord) error {
	f.runs = append(f.runs, rec)
	return nil
}
func (f *fakeStore) UpdateSummaries(_ context.Context, rec runbook.RunRecord) error {
	for i := range f.runs {
		if f.runs[i].ID == rec.ID && f.runs[i].WorkspaceID == rec.WorkspaceID {
			f.runs[i] = rec
			return nil
		}
	}
	return nil
}
func (f *fakeStore) PruneRuns(_ context.Context, _, _ string, _ time.Time) ([]string, error) {
	f.pruneCalls++
	return f.pruneDirs, nil
}
func (f *fakeStore) ListRuns(_ context.Context, ws, runbookID string, _ int) ([]runbook.RunRecord, error) {
	var out []runbook.RunRecord
	for _, r := range f.runs {
		if r.WorkspaceID == ws && (runbookID == "" || r.RunbookID == runbookID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func key(ws, id string) string { return ws + "/" + id }

func (f *fakeStore) Register(_ context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	k := key(r.WorkspaceID, r.ID)
	if prev, ok := f.data[k]; ok {
		r.Version = prev.Version + 1
	} else {
		r.Version = 1
	}
	r.Active = true
	f.data[k] = r
	return r, nil
}
func (f *fakeStore) Get(_ context.Context, ws, id string) (runbook.Runbook, error) {
	r, ok := f.data[key(ws, id)]
	if !ok {
		return runbook.Runbook{}, runbook.ErrRunbookNotFound
	}
	return r, nil
}
func (f *fakeStore) List(_ context.Context, ws string, activeOnly bool) ([]runbook.Runbook, error) {
	var out []runbook.Runbook
	for _, r := range f.data {
		if r.WorkspaceID == ws && (!activeOnly || r.Active) {
			out = append(out, r)
		}
	}
	return out, nil
}
func (f *fakeStore) Deactivate(_ context.Context, ws, id string) error {
	k := key(ws, id)
	r, ok := f.data[k]
	if !ok {
		return runbook.ErrRunbookNotFound
	}
	r.Active = false
	f.data[k] = r
	return nil
}
func (f *fakeStore) Delete(_ context.Context, ws, id string) error {
	k := key(ws, id)
	if _, ok := f.data[k]; !ok {
		return runbook.ErrRunbookNotFound
	}
	delete(f.data, k)
	return nil
}

func sampleRunbook() runbook.Runbook {
	return runbook.Runbook{
		ID: "rb-1", WorkspaceID: "WS", Title: "Redeploy",
		Steps: []runbook.Step{
			{Command: "go build ./...", Target: runbook.TargetLocal},
			{Command: "codesign", Target: runbook.TargetLocal},
		},
	}
}

func TestService_Register_ValidatesAndVersions(t *testing.T) {
	svc := runbookapp.NewService(newFakeStore(), newFakeStore())
	ctx := context.Background()

	r1, err := svc.Register(ctx, sampleRunbook())
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if r1.Version != 1 {
		t.Errorf("version = %d, want 1", r1.Version)
	}
	// Step indexes normalized positionally.
	if r1.Steps[1].Index != 1 {
		t.Errorf("step[1].Index = %d, want 1", r1.Steps[1].Index)
	}

	r2, err := svc.Register(ctx, sampleRunbook())
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if r2.Version != 2 {
		t.Errorf("version after upsert = %d, want 2", r2.Version)
	}
}

func TestService_Register_RejectsInvalid(t *testing.T) {
	svc := runbookapp.NewService(newFakeStore(), newFakeStore())
	bad := sampleRunbook()
	bad.Steps[0].Command = "" // empty command
	if _, err := svc.Register(context.Background(), bad); !errors.Is(err, runbook.ErrInvalidStep) {
		t.Fatalf("err = %v, want ErrInvalidStep", err)
	}
}

func TestService_RecordAndListRuns(t *testing.T) {
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	ctx := context.Background()
	rec := runbook.RunRecord{
		ID: "run-1", WorkspaceID: "WS", RunbookID: "rb-1", Status: runbook.RunSucceeded,
		Steps: []runbook.StepResult{{Index: 0, Target: runbook.TargetLocal, Status: "succeeded"}},
	}
	if err := svc.RecordRun(ctx, rec); err != nil {
		t.Fatalf("record run: %v", err)
	}
	if err := svc.RecordRun(ctx, runbook.RunRecord{WorkspaceID: "WS"}); err == nil {
		t.Error("record run without id/runbook_id should fail")
	}
	runs, err := svc.ListRuns(ctx, "WS", "rb-1", 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("list runs: %v, n=%d", err, len(runs))
	}
}

func TestService_RecordRun_PrunesAndRemovesDirs(t *testing.T) {
	// A dir that PruneRuns will report as deleted → RecordRun must os.RemoveAll it.
	dir := filepath.Join(t.TempDir(), "old-run")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fs := newFakeStore()
	fs.pruneDirs = []string{dir}
	svc := runbookapp.NewService(fs, fs)

	err := svc.RecordRun(context.Background(), runbook.RunRecord{
		ID: "run-1", WorkspaceID: "WS", RunbookID: "rb-1", Status: runbook.RunSucceeded,
	})
	if err != nil {
		t.Fatalf("record run: %v", err)
	}
	if fs.pruneCalls != 1 {
		t.Errorf("RecordRun should prune once, got %d", fs.pruneCalls)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("pruned run dir should be removed from disk, still present: %v", err)
	}
}

func TestService_ShowListDeactivate(t *testing.T) {
	svc := runbookapp.NewService(newFakeStore(), newFakeStore())
	ctx := context.Background()
	if _, err := svc.Register(ctx, sampleRunbook()); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Show(ctx, "WS", "rb-1")
	if err != nil || got.ID != "rb-1" {
		t.Fatalf("show: %v, %+v", err, got)
	}
	if _, err := svc.Show(ctx, "OTHER", "rb-1"); !errors.Is(err, runbook.ErrRunbookNotFound) {
		t.Errorf("cross-workspace show should be NotFound, got %v", err)
	}

	list, _ := svc.List(ctx, "WS", true)
	if len(list) != 1 {
		t.Errorf("active list = %d, want 1", len(list))
	}
	if err := svc.Deactivate(ctx, "WS", "rb-1"); err != nil {
		t.Fatal(err)
	}
	list, _ = svc.List(ctx, "WS", true)
	if len(list) != 0 {
		t.Errorf("active list after deactivate = %d, want 0", len(list))
	}
}

func oneShot(id string, createdAt time.Time) runbook.Runbook {
	return runbook.Runbook{ID: id, WorkspaceID: "WS", Type: runbook.TypeOneShot, Active: true, CreatedAt: createdAt}
}

func TestService_PruneRunbooks(t *testing.T) {
	now := time.Now()
	fs := newFakeStore()
	fs.data[key("WS", "ran")] = oneShot("ran", now)   // executed → prune
	fs.runs = append(fs.runs, runbook.RunRecord{ID: "r1", WorkspaceID: "WS", RunbookID: "ran", Status: runbook.RunSucceeded})
	fs.data[key("WS", "fresh")] = oneShot("fresh", now) // fresh, never run → keep
	fs.data[key("WS", "old")] = oneShot("old", now.Add(-30*24*time.Hour)) // old, never run → prune
	fs.data[key("WS", "keep")] = runbook.Runbook{ID: "keep", WorkspaceID: "WS", Type: runbook.TypeWorkspaceReusable, Active: true, CreatedAt: now.Add(-365 * 24 * time.Hour)}

	svc := runbookapp.NewService(fs, fs)
	ctx := context.Background()

	pruned, err := svc.PruneRunbooks(ctx, "WS", runbookapp.PruneOpts{OlderThanDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 2 {
		t.Fatalf("soft prune = %v, want 2 (ran, old)", pruned)
	}
	if r, _ := fs.Get(ctx, "WS", "ran"); r.Active {
		t.Error("soft prune must deactivate the executed one-shot")
	}
	if _, err := fs.Get(ctx, "WS", "ran"); err != nil {
		t.Error("soft prune must keep the row (reversible)")
	}
	if r, _ := fs.Get(ctx, "WS", "fresh"); !r.Active {
		t.Error("fresh, never-run one-shot must be kept")
	}
	if r, _ := fs.Get(ctx, "WS", "keep"); !r.Active {
		t.Error("workspace-reusable must never be pruned")
	}

	// hard prune physically deletes the candidate.
	fs2 := newFakeStore()
	fs2.data[key("WS", "ran")] = oneShot("ran", now)
	fs2.runs = append(fs2.runs, runbook.RunRecord{ID: "r1", WorkspaceID: "WS", RunbookID: "ran", Status: runbook.RunSucceeded})
	svc2 := runbookapp.NewService(fs2, fs2)
	pruned2, err := svc2.PruneRunbooks(ctx, "WS", runbookapp.PruneOpts{Hard: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned2) != 1 {
		t.Fatalf("hard prune = %v, want 1", pruned2)
	}
	if _, err := fs2.Get(ctx, "WS", "ran"); err == nil {
		t.Error("hard prune must physically delete the runbook")
	}
}
