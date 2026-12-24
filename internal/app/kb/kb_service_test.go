package kbapp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// ── fakeKBRepo ────────────────────────────────────────────────────────────────

type fakeKBRepo struct {
	entries       map[string]kb.KBEntry
	addCalled     int
	searchResults []kb.KBEntry // returned verbatim by Search; nil by default (unused by most tests)
}

func newFakeKBRepo() *fakeKBRepo {
	return &fakeKBRepo{entries: make(map[string]kb.KBEntry)}
}

func (r *fakeKBRepo) Add(_ context.Context, e kb.KBEntry) (kb.KBEntry, error) {
	r.addCalled++
	r.entries[e.ID] = e
	return e, nil
}

func (r *fakeKBRepo) Get(_ context.Context, id string) (kb.KBEntry, error) {
	e, ok := r.entries[id]
	if !ok {
		return kb.KBEntry{}, kb.ErrNotFound
	}
	return e, nil
}

func (r *fakeKBRepo) List(_ context.Context, _ string, _ kb.KBStatus, _ []string) ([]kb.KBEntry, error) {
	return nil, nil
}

func (r *fakeKBRepo) Update(_ context.Context, e kb.KBEntry) error {
	r.entries[e.ID] = e
	return nil
}

func (r *fakeKBRepo) Delete(_ context.Context, id string) error {
	delete(r.entries, id)
	return nil
}

func (r *fakeKBRepo) Publish(_ context.Context, id string) error {
	e, ok := r.entries[id]
	if !ok {
		return kb.ErrNotFound
	}
	e.Status = kb.KBPublished
	r.entries[id] = e
	return nil
}

func (r *fakeKBRepo) Deprecate(_ context.Context, id string) error {
	e, ok := r.entries[id]
	if !ok {
		return kb.ErrNotFound
	}
	if e.Status != kb.KBPublished {
		return kb.ErrInvalidTransition
	}
	e.Status = kb.KBDeprecated
	r.entries[id] = e
	return nil
}

func (r *fakeKBRepo) Search(_ context.Context, _, _ string) ([]kb.KBEntry, error) {
	return r.searchResults, nil
}

func (r *fakeKBRepo) GetUnindexed(_ context.Context, _ string, _ int) ([]kb.KBEntry, error) {
	return nil, nil
}

func (r *fakeKBRepo) MarkRAGIndexed(_ context.Context, _ string, _ time.Time) error {
	return nil
}

// ── fakeRAGIndexer ────────────────────────────────────────────────────────────

type ragCall struct {
	op      string // "index" | "delete" | "search"
	docID   string
	wsID    string
	text    string
}

type fakeRAGIndexer struct {
	calls      []ragCall
	indexErr   error    // returned by every Index call when set
	searchIDs  []string // returned verbatim by Search; nil by default
	gotSearchK int      // captures the k passed to the last Search call
}

func (f *fakeRAGIndexer) Index(_ context.Context, docID, workspaceID, text string) error {
	f.calls = append(f.calls, ragCall{op: "index", docID: docID, wsID: workspaceID, text: text})
	return f.indexErr
}

func (f *fakeRAGIndexer) Delete(_ context.Context, docID string) error {
	f.calls = append(f.calls, ragCall{op: "delete", docID: docID})
	return nil
}

func (f *fakeRAGIndexer) Search(_ context.Context, _, _ string, k int) ([]string, error) {
	f.calls = append(f.calls, ragCall{op: "search"})
	f.gotSearchK = k
	return f.searchIDs, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func mustDraftEntry(t *testing.T, wsID, problem, solution string) kb.KBEntry {
	t.Helper()
	e, err := kb.NewKBEntry(wsID, problem, nil, solution, "", "rationale", nil)
	if err != nil {
		t.Fatalf("NewKBEntry: %v", err)
	}
	return e
}

// ── T01 tests ─────────────────────────────────────────────────────────────────

// TestPublish_IndexesTwoDocs verifies that Publish calls rag.Index exactly twice:
// once with the ":problem" suffix and once with the ":solution" suffix.
func TestPublish_IndexesTwoDocs(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBService(repo, rag, nil)
	ctx := context.Background()

	entry := mustDraftEntry(t, "ws-1", "the problem", "the solution")
	stored, err := repo.Add(ctx, entry)
	if err != nil {
		t.Fatalf("repo.Add: %v", err)
	}

	published, err := svc.Publish(ctx, stored.ID)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if published.Status != kb.KBPublished {
		t.Errorf("expected published status, got %q", published.Status)
	}

	indexCalls := filterCalls(rag.calls, "index")
	if len(indexCalls) != 2 {
		t.Fatalf("expected 2 rag.Index calls, got %d", len(indexCalls))
	}

	wantProblemID := stored.ID + ":problem"
	wantSolutionID := stored.ID + ":solution"
	if indexCalls[0].docID != wantProblemID {
		t.Errorf("first index call docID = %q, want %q", indexCalls[0].docID, wantProblemID)
	}
	if indexCalls[1].docID != wantSolutionID {
		t.Errorf("second index call docID = %q, want %q", indexCalls[1].docID, wantSolutionID)
	}
}

// TestPublish_FailsIfRAGFails verifies that a rag.Index error causes Publish to
// return an error rather than silently fire-and-forget.
func TestPublish_FailsIfRAGFails(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{indexErr: errors.New("embedding service unavailable")}
	svc := kbapp.NewKBService(repo, rag, nil)
	ctx := context.Background()

	entry := mustDraftEntry(t, "ws-2", "some problem", "some solution")
	stored, _ := repo.Add(ctx, entry)

	_, err := svc.Publish(ctx, stored.ID)
	if err == nil {
		t.Fatal("expected error from Publish when RAG fails, got nil")
	}
}

// ── T02 (Deprecate) tests ─────────────────────────────────────────────────────

// TestDeprecate_DeletesRAGDocs verifies that rag.Delete is called for both
// ":problem" and ":solution" documents before repo.Deprecate.
func TestDeprecate_DeletesRAGDocs(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBService(repo, rag, nil)
	ctx := context.Background()

	entry := mustDraftEntry(t, "ws-3", "deprecate me", "solution here")
	stored, _ := repo.Add(ctx, entry)
	// Publish first so Deprecate can transition from published → deprecated.
	if _, err := svc.Publish(ctx, stored.ID); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	rag.calls = nil // reset; we only care about Delete calls from Deprecate

	if err := svc.Deprecate(ctx, stored.ID); err != nil {
		t.Fatalf("Deprecate: %v", err)
	}

	deleteCalls := filterCalls(rag.calls, "delete")
	if len(deleteCalls) != 2 {
		t.Fatalf("expected 2 rag.Delete calls, got %d", len(deleteCalls))
	}
	wantProblemID := stored.ID + ":problem"
	wantSolutionID := stored.ID + ":solution"
	gotIDs := map[string]bool{deleteCalls[0].docID: true, deleteCalls[1].docID: true}
	if !gotIDs[wantProblemID] {
		t.Errorf("missing Delete call for %q; calls: %v", wantProblemID, deleteCalls)
	}
	if !gotIDs[wantSolutionID] {
		t.Errorf("missing Delete call for %q; calls: %v", wantSolutionID, deleteCalls)
	}

	// Verify the entry is deprecated in the repo.
	updated, _ := repo.Get(ctx, stored.ID)
	if updated.Status != kb.KBDeprecated {
		t.Errorf("expected deprecated status after Deprecate, got %q", updated.Status)
	}
}

// ── T03 (Update) tests ────────────────────────────────────────────────────────

// TestUpdate_PublishedReindexes verifies that editing a published entry updates the
// repo AND re-indexes both RAG documents, so semantic search reflects the edit
// (CD-KB-TIP-CRUD — replaces the destructive deprecate-and-re-add workaround).
func TestUpdate_PublishedReindexes(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBService(repo, rag, nil)
	ctx := context.Background()

	entry := mustDraftEntry(t, "ws-4", "published entry problem", "published solution")
	stored, _ := repo.Add(ctx, entry)
	if _, err := svc.Publish(ctx, stored.ID); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	rag.calls = nil // observe only the update's re-index

	if err := svc.Update(ctx, stored.ID, "new problem", nil, "new solution", "", "", nil); err != nil {
		t.Fatalf("Update on published entry must succeed, got %v", err)
	}
	updated, _ := repo.Get(ctx, stored.ID)
	if updated.Problem != "new problem" {
		t.Errorf("repo not updated, got problem %q", updated.Problem)
	}
	idx := filterCalls(rag.calls, "index")
	if len(idx) != 2 {
		t.Fatalf("expected 2 re-index calls (problem+solution), got %d", len(idx))
	}
	if idx[0].docID != stored.ID+":problem" || idx[1].docID != stored.ID+":solution" {
		t.Errorf("re-index docIDs wrong: %q, %q", idx[0].docID, idx[1].docID)
	}
	if idx[0].text != "new problem" {
		t.Errorf("problem doc not refreshed, got %q", idx[0].text)
	}
}

// TestUpdate_RejectsDeprecated verifies a deprecated (retired) entry is terminal.
func TestUpdate_RejectsDeprecated(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBService(repo, rag, nil)
	ctx := context.Background()

	entry := mustDraftEntry(t, "ws-4", "p", "s")
	stored, _ := repo.Add(ctx, entry)
	if _, err := svc.Publish(ctx, stored.ID); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if err := svc.Deprecate(ctx, stored.ID); err != nil {
		t.Fatalf("Deprecate: %v", err)
	}
	if err := svc.Update(ctx, stored.ID, "x", nil, "y", "", "", nil); !errors.Is(err, kb.ErrCannotUpdateDeprecated) {
		t.Errorf("expected ErrCannotUpdateDeprecated, got %v", err)
	}
}

// ── Search tag filter tests (CD-KB-SEARCH-TAG-FILTER) ──────────────────────────

// TestSearch_NoTags_UnchangedBehavior verifies that omitting tags leaves k as
// the RAG search bound (no oversampling) and returns entries regardless of
// their tags — the exact behaviour before this parameter existed.
func TestSearch_NoTags_UnchangedBehavior(t *testing.T) {
	repo := newFakeKBRepo()
	repo.entries["kb-a"] = kb.KBEntry{ID: "kb-a", Tags: []string{"design-decision"}}
	rag := &fakeRAGIndexer{searchIDs: []string{"kb-a:problem"}}
	svc := kbapp.NewKBService(repo, rag, nil)

	results, err := svc.Search(context.Background(), "ws", "q", 5, nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rag.gotSearchK != 5 {
		t.Errorf("got rag search k=%d, want unchanged k=5 (no oversample without tags)", rag.gotSearchK)
	}
	if len(results) != 1 || results[0].ID != "kb-a" {
		t.Errorf("got %v, want [kb-a] regardless of its tags", results)
	}
}

// TestSearch_WithTags_FiltersFTSAndRAGResults verifies that entries lacking
// every requested tag are excluded from both the FTS and RAG-hydrated result
// sets, and that only matching entries survive.
func TestSearch_WithTags_FiltersFTSAndRAGResults(t *testing.T) {
	repo := newFakeKBRepo()
	repo.entries["kb-rag-match"] = kb.KBEntry{ID: "kb-rag-match", Tags: []string{"adhoc", "path:a.sh"}}
	repo.entries["kb-rag-nomatch"] = kb.KBEntry{ID: "kb-rag-nomatch", Tags: []string{"design-decision"}}
	repo.searchResults = []kb.KBEntry{
		{ID: "kb-fts-match", Tags: []string{"adhoc"}},
		{ID: "kb-fts-nomatch", Tags: []string{"bug-resolved"}},
	}
	rag := &fakeRAGIndexer{searchIDs: []string{"kb-rag-match:problem", "kb-rag-nomatch:problem"}}
	svc := kbapp.NewKBService(repo, rag, nil)

	results, err := svc.Search(context.Background(), "ws", "q", 10, []string{"adhoc"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	gotIDs := map[string]bool{}
	for _, e := range results {
		gotIDs[e.ID] = true
	}
	if !gotIDs["kb-fts-match"] || !gotIDs["kb-rag-match"] {
		t.Errorf("got %v, want both kb-fts-match and kb-rag-match (both tagged adhoc)", results)
	}
	if gotIDs["kb-fts-nomatch"] || gotIDs["kb-rag-nomatch"] {
		t.Errorf("got %v, must exclude entries without the adhoc tag", results)
	}
}

// TestSearch_WithTags_OversamplesRAGSearch verifies that requesting tags
// widens the RAG search bound by kbServiceSearchOversampleFactor — the
// compensation for filtering out-of-scope hits after the fact.
func TestSearch_WithTags_OversamplesRAGSearch(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBService(repo, rag, nil)

	if _, err := svc.Search(context.Background(), "ws", "q", 5, []string{"adhoc"}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rag.gotSearchK != 20 {
		t.Errorf("got rag search k=%d, want oversampled 5*4=20 when tags are given", rag.gotSearchK)
	}
}

// ── utility ───────────────────────────────────────────────────────────────────

func filterCalls(calls []ragCall, op string) []ragCall {
	var out []ragCall
	for _, c := range calls {
		if c.op == op {
			out = append(out, c)
		}
	}
	return out
}
