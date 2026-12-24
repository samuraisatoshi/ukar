
package vaultcompress

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

type fakeDocWriter struct {
	mu      sync.Mutex
	written map[string]string
	err     error
}

func (f *fakeDocWriter) WriteRaw(cmd vault.WriteRawCmd) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.written == nil {
		f.written = map[string]string{}
	}
	f.written[cmd.Path] = cmd.Content
	return nil
}

type fakeBackup struct {
	mu        sync.Mutex
	committed []string
	err       error
}

func (f *fakeBackup) CommitBackup(_ context.Context, docRelPath, _ string) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.committed = append(f.committed, docRelPath)
	return nil
}

func newDoneJob(t *testing.T) (*CompressJobManager, string, *fakeDocReader) {
	t.Helper()
	docs := &fakeDocReader{
		docs:  []vault.VaultDocument{{Path: "scope/CD-1.md"}},
		texts: map[string]string{"scope/CD-1.md": fixtureDoc},
	}
	cards := fakeCardReader{cards: map[string]kanban.Card{"CD-1": fixtureCompressCard()}}
	judge := fakeJudge{verdictByHeading: map[string]JudgeVerdict{
		"Decisão": {Action: "compress", Condensed: "Decisão condensada.", Rationale: "sem perda"},
	}}
	mgr := NewCompressJobManager(docs, cards, judge, fakeClock{now: time.Now()})

	view, _, err := mgr.Start(context.Background(), "scope")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitDone(t, mgr, view.JobID)
	return mgr, view.JobID, docs
}

func TestApplier_Apply(t *testing.T) {
	mgr, jobID, docs := newDoneJob(t)
	writer := &fakeDocWriter{}
	backup := &fakeBackup{}
	applier := NewApplier(mgr, docs, writer, backup)

	result, err := applier.Apply(context.Background(), jobID)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Docs) != 1 || !result.Docs[0].Applied || result.Docs[0].ItemsApplied != 2 {
		t.Fatalf("result.Docs = %+v, want 1 applied doc with 2 items", result.Docs)
	}

	if len(backup.committed) != 1 || backup.committed[0] != "scope/CD-1.md" {
		t.Fatalf("backup.committed = %v, want exactly [scope/CD-1.md]", backup.committed)
	}

	written := writer.written["scope/CD-1.md"]
	if strings.Contains(written, "Fazer X") {
		t.Errorf("written content still contains the S1-removed checkbox line: %q", written)
	}
	if strings.Contains(written, "Texto longo de decisão") {
		t.Errorf("written content still contains the original narrative text, want it replaced: %q", written)
	}
	if !strings.Contains(written, "Decisão condensada.") {
		t.Errorf("written content missing the judge's condensed text: %q", written)
	}
}

func TestApplier_Apply_JobNotFound(t *testing.T) {
	mgr := NewCompressJobManager(&fakeDocReader{}, fakeCardReader{cards: map[string]kanban.Card{}}, fakeJudge{}, fakeClock{now: time.Now()})
	applier := NewApplier(mgr, &fakeDocReader{}, &fakeDocWriter{}, &fakeBackup{})

	_, err := applier.Apply(context.Background(), "no-such-job")
	if err != ErrJobNotFound {
		t.Fatalf("err = %v, want ErrJobNotFound", err)
	}
}

func TestApplier_Apply_JobNotDone(t *testing.T) {
	block := make(chan struct{})
	docs := &fakeDocReader{
		docs:  []vault.VaultDocument{{Path: "scope/CD-1.md"}},
		texts: map[string]string{"scope/CD-1.md": fixtureDoc},
		block: block,
	}
	cards := fakeCardReader{cards: map[string]kanban.Card{"CD-1": fixtureCompressCard()}}
	mgr := NewCompressJobManager(docs, cards, fakeJudge{}, fakeClock{now: time.Now()})
	applier := NewApplier(mgr, docs, &fakeDocWriter{}, &fakeBackup{})

	view, _, err := mgr.Start(context.Background(), "scope")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	_, err = applier.Apply(context.Background(), view.JobID)
	if err != ErrJobNotDone {
		t.Fatalf("err = %v, want ErrJobNotDone", err)
	}
	close(block)
	waitDone(t, mgr, view.JobID)
}

func TestApplier_Apply_BackupFailureStopsThatDocOnly(t *testing.T) {
	mgr, jobID, docs := newDoneJob(t)
	writer := &fakeDocWriter{}
	backup := &fakeBackup{err: context.DeadlineExceeded}
	applier := NewApplier(mgr, docs, writer, backup)

	result, err := applier.Apply(context.Background(), jobID)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Docs) != 1 || result.Docs[0].Applied || result.Docs[0].Error == "" {
		t.Fatalf("result.Docs = %+v, want 1 unapplied doc with a backup error", result.Docs)
	}
	if len(writer.written) != 0 {
		t.Fatalf("writer.written = %v, want nothing written when backup fails", writer.written)
	}
}

