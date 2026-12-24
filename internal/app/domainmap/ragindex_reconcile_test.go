package dmapp

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Rules under test: 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decisions 1-5, 7, 10).

type runLog struct{ events []string }

type recordingPort struct {
	log  *runLog
	docs []domainmap.RAGIndexDoc
	err  error
}

func (p *recordingPort) IndexDoc(context.Context, string, string, map[string]string) error {
	return nil
}

func (p *recordingPort) IndexDocsBatch(_ context.Context, docs []domainmap.RAGIndexDoc) error {
	p.log.events = append(p.log.events, "batch")
	if p.err != nil {
		return p.err
	}
	p.docs = append(p.docs, docs...)
	return nil
}

type fakeOrphanFiles struct {
	files map[string]struct{}
	err   error
}

func (f *fakeOrphanFiles) RemovableOrphanFiles(context.Context, string) (map[string]struct{}, error) {
	return f.files, f.err
}

type fakeReconciler struct {
	log       *runLog
	report    domainmap.CorpusReconcileReport
	err       error
	calls     int
	workspace string
	revisions map[string]string
}

func (f *fakeReconciler) ReconcileCorpus(_ context.Context, ws string, revisions map[string]string) (domainmap.CorpusReconcileReport, error) {
	f.log.events = append(f.log.events, "reconcile")
	f.calls++
	f.workspace, f.revisions = ws, revisions
	return f.report, f.err
}

type runFixture struct {
	log   *runLog
	port  *recordingPort
	rec   *fakeReconciler
	clock fixedClock
	svc   *RAGIndexService
}

func newRunFixture(entities []domainmap.CodeEntity, relations []domainmap.Relation, orphanFiles ...string) *runFixture {
	log := &runLog{}
	fx := &runFixture{log: log, port: &recordingPort{log: log}, rec: &fakeReconciler{log: log}, clock: fixedClock{t: time.Now()}}
	fx.svc = NewRAGIndexService(&stubEntityReader{entities: entities}, &stubRelationReader{relations: relations}, fx.port, fx.clock)
	set := make(map[string]struct{}, len(orphanFiles))
	for _, f := range orphanFiles {
		set[f] = struct{}{}
	}
	fx.svc.SetOrphanFileSource(&fakeOrphanFiles{files: set})
	fx.svc.SetCorpusReconciler(fx.rec)
	return fx
}

func entityAt(fqn, file string) domainmap.CodeEntity {
	return domainmap.CodeEntity{FQN: fqn, Name: fqn, Kind: "func", File: file, Line: 1, WorkspaceID: "ws"}
}

func docIDs(docs []domainmap.RAGIndexDoc) []string {
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	return ids
}

func TestRAGIndexRun_SkipsOnlyEntitiesOfRemovableOrphanFiles(t *testing.T) {
	entities := []domainmap.CodeEntity{
		entityAt("live.A", "/repo/a.go"),
		entityAt("wt.Only", "/repo/.ukar/worktrees/x/only.go"), // owned only by a removable orphan layer
		entityAt("blocked.B", "/repo/.ukar/worktrees/y/b.go"),  // blocked layer: its file is not in the set
		entityAt("shared.C", ""),                              // no file: never skipped
	}
	fx := newRunFixture(entities, nil, "/repo/.ukar/worktrees/x/only.go")
	var progress [][2]int

	report, err := fx.svc.IndexAllWithProgress(context.Background(), "ws", false, func(i, n int) { progress = append(progress, [2]int{i, n}) })
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if want := []string{"live.A", "blocked.B", "shared.C"}; !reflect.DeepEqual(docIDs(fx.port.docs), want) {
		t.Fatalf("indexed %v, want %v", docIDs(fx.port.docs), want)
	}
	if report.Indexed != 3 || report.SkippedOrphan != 1 {
		t.Errorf("report = %+v, want 3 indexed and 1 skipped", report)
	}
	if len(progress) == 0 || progress[0] != [2]int{0, 3} || progress[len(progress)-1] != [2]int{3, 3} {
		t.Errorf("progress %v must count only the entities that are indexed", progress)
	}
}

func TestRAGIndexRun_ReconcilesAfterEveryBatchWithTheRevisionsOfTheIndexedDocsOnly(t *testing.T) {
	const n = 300 // three batches of 128/128/44
	entities := make([]domainmap.CodeEntity, 0, n+1)
	for i := 0; i < n; i++ {
		entities = append(entities, entityAt(fmt.Sprintf("pkg.E%03d", i), "/repo/e.go"))
	}
	entities = append(entities, entityAt("wt.Skipped", "/wt/s.go"))
	fx := newRunFixture(entities, nil, "/wt/s.go")

	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err != nil {
		t.Fatalf("run: %v", err)
	}

	wantEvents := []string{"batch", "batch", "batch", "reconcile"}
	if !reflect.DeepEqual(fx.log.events, wantEvents) {
		t.Fatalf("events = %v, want %v: the cleanup may only run once every document is written", fx.log.events, wantEvents)
	}
	if fx.rec.workspace != "ws" || len(fx.rec.revisions) != n {
		t.Fatalf("reconcile got ws=%q with %d revisions, want ws and %d", fx.rec.workspace, len(fx.rec.revisions), n)
	}
	if _, skipped := fx.rec.revisions["wt.Skipped"]; skipped {
		t.Fatal("a skipped entity must not be in the revisions: its documents are not this run's to judge")
	}
	for _, d := range fx.port.docs {
		if fx.rec.revisions[d.ID] != d.Tags[domainmap.DocRevisionTag] || d.Tags[domainmap.DocRevisionTag] == "" {
			t.Fatalf("doc %s: revision %q in the tag, %q handed to the cleanup", d.ID, d.Tags[domainmap.DocRevisionTag], fx.rec.revisions[d.ID])
		}
	}
}

func TestRAGIndexRun_ReportsWhatTheCleanupRemoved(t *testing.T) {
	fx := newRunFixture([]domainmap.CodeEntity{entityAt("pkg.A", "/a.go")}, nil)
	fx.rec.report = domainmap.CorpusReconcileReport{Vanished: 7, StaleRevision: 5, More: true}

	report, err := fx.svc.IndexAllWithProgress(context.Background(), "ws", false, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.DeletedStale != 12 || !report.MoreStale {
		t.Errorf("report = %+v, want 12 deleted and more=true", report)
	}
}

func TestRAGIndexRun_BatchFailureSkipsTheCleanupAndKeepsTheCooldownFree(t *testing.T) {
	fx := newRunFixture([]domainmap.CodeEntity{entityAt("pkg.A", "/a.go")}, nil)
	fx.port.err = errors.New("embed backend down")

	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err == nil {
		t.Fatal("a failed batch must fail the run")
	}
	if fx.rec.calls != 0 {
		t.Fatal("the cleanup must not run after a failed batch: documents not yet written would lose their old chunks")
	}
	fx.port.err = nil
	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err != nil {
		t.Fatalf("a failed run must not start the cooldown, got %v", err)
	}
}

func TestRAGIndexRun_CleanupFailureNamesTheCleanupAndKeepsTheCooldownFree(t *testing.T) {
	fx := newRunFixture([]domainmap.CodeEntity{entityAt("pkg.A", "/a.go"), entityAt("pkg.B", "/b.go")}, nil)
	boom := errors.New("connection reset")
	fx.rec.err = boom

	report, err := fx.svc.IndexAllWithProgress(context.Background(), "ws", false, nil)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "stale-document cleanup") {
		t.Fatalf("err = %v, want the cleanup named and the cause wrapped", err)
	}
	if report.Indexed != 2 {
		t.Errorf("report.Indexed = %d, want 2: the index itself completed", report.Indexed)
	}

	fx.rec.err = nil
	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err != nil {
		t.Fatalf("a run whose cleanup failed must not start the cooldown, got %v", err)
	}
	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); !errors.Is(err, domainmap.ErrReindexRateLimited) {
		t.Fatalf("a clean run must start the cooldown, got %v", err)
	}
}

func TestRAGIndexRun_OrphanSourceFailureFailsTheRunBeforeIndexing(t *testing.T) {
	fx := newRunFixture([]domainmap.CodeEntity{entityAt("pkg.A", "/a.go")}, nil)
	boom := errors.New("layers unreadable")
	fx.svc.SetOrphanFileSource(&fakeOrphanFiles{err: boom})

	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); !errors.Is(err, boom) {
		t.Fatalf("err = %v; a source that cannot say what is orphaned must not be read as 'nothing is'", err)
	}
	if len(fx.port.docs) != 0 || fx.rec.calls != 0 {
		t.Fatal("nothing may be indexed or cleaned when the skip decision failed")
	}
}

func TestRAGIndexRun_DocumentsAreBoundedAndTaggedWithTheirRevision(t *testing.T) {
	var relations []domainmap.Relation
	for i := 0; i < 5000; i++ {
		relations = append(relations,
			domainmap.Relation{From: "pkg.Hub", To: fmt.Sprintf("pkg.Callee%05d", i), Kind: domainmap.RelationKindCalls},
			domainmap.Relation{From: fmt.Sprintf("pkg.Caller%05d", i), To: "pkg.Hub", Kind: domainmap.RelationKindCalls})
	}
	fx := newRunFixture([]domainmap.CodeEntity{entityAt("pkg.Hub", "/hub.go")}, relations)

	if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err != nil {
		t.Fatalf("run: %v", err)
	}
	d := fx.port.docs[0]
	if r := utf8.RuneCountInString(d.Content); r > domainmap.EntityDocMaxRunes {
		t.Errorf("content has %d runes, cap %d", r, domainmap.EntityDocMaxRunes)
	}
	for _, tag := range []string{"calls", "called_by"} {
		if r := utf8.RuneCountInString(d.Tags[tag]); r == 0 || r > domainmap.EntityTagMaxChars || !strings.HasSuffix(d.Tags[tag], " more)") {
			t.Errorf("tag %s has %d chars, want 1..%d ended by a marker", tag, r, domainmap.EntityTagMaxChars)
		}
	}
	if d.Tags[domainmap.DocRevisionTag] == "" || d.Tags["entity_id"] != "pkg.Hub" || d.Tags["workspace_id"] != "ws" {
		t.Errorf("tags = %v, want the revision plus the existing identity tags", d.Tags)
	}
}

func TestRAGIndexRun_TheSameGraphGivesTheSameDocumentsWhateverTheRelationOrder(t *testing.T) {
	var forward, backward []domainmap.Relation
	for i := 0; i < 400; i++ {
		forward = append(forward, domainmap.Relation{From: "pkg.Hub", To: fmt.Sprintf("pkg.C%04d", i), Kind: domainmap.RelationKindCalls})
	}
	for i := len(forward) - 1; i >= 0; i-- {
		backward = append(backward, forward[i])
	}
	hub := []domainmap.CodeEntity{entityAt("pkg.Hub", "/hub.go")}

	a, b := newRunFixture(hub, forward), newRunFixture(hub, backward)
	for _, fx := range []*runFixture{a, b} {
		if _, err := fx.svc.IndexAll(context.Background(), "ws", false); err != nil {
			t.Fatalf("run: %v", err)
		}
	}
	if !reflect.DeepEqual(a.port.docs, b.port.docs) {
		t.Fatal("documents depend on the order the relations are listed in: the revision would change between runs and the cleanup would rewrite unchanged documents")
	}
}
