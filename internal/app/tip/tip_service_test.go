package tipapp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// ---------------------------------------------------------------------------
// fakeTipRepo — in-memory TipRepository for tests
// ---------------------------------------------------------------------------

type fakeTipRepo struct {
	mu           sync.Mutex
	tips         map[string]tip.Tip
	deleteOrder  []string
	ragIndexedAt map[string]time.Time
}

func newFakeTipRepo() *fakeTipRepo {
	return &fakeTipRepo{
		tips:         make(map[string]tip.Tip),
		ragIndexedAt: make(map[string]time.Time),
	}
}

func (r *fakeTipRepo) Add(_ context.Context, t tip.Tip) (tip.Tip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Idempotency: check for existing tip with same (workspaceID, contentHash).
	for _, existing := range r.tips {
		if existing.WorkspaceID == t.WorkspaceID && existing.ContentHash() == t.ContentHash() {
			return existing, nil
		}
	}
	r.tips[t.ID] = t
	return t, nil
}

func (r *fakeTipRepo) List(_ context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []tip.Tip
	for _, t := range r.tips {
		if t.WorkspaceID != workspaceID {
			continue
		}
		if category != "" && t.Category != category {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (r *fakeTipRepo) Update(_ context.Context, t tip.Tip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.tips[t.ID]
	if !ok {
		return tip.ErrNotFound
	}
	// Simulate UNIQUE(workspace_id, content_hash): reject a collision with another tip.
	for id, other := range r.tips {
		if id != t.ID && other.WorkspaceID == t.WorkspaceID && other.ContentHash() == t.ContentHash() {
			return tip.ErrDuplicateContent
		}
	}
	existing.Content = t.Content
	existing.Category = t.Category // CreatedAt/WorkspaceID preserved from the stored row
	r.tips[t.ID] = existing
	return nil
}

func (r *fakeTipRepo) Delete(_ context.Context, tipID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleteOrder = append(r.deleteOrder, "repo:"+tipID)
	delete(r.tips, tipID)
	return nil
}

func (r *fakeTipRepo) GetUnindexed(_ context.Context, workspaceID string, limit int) ([]tip.Tip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []tip.Tip
	for _, t := range r.tips {
		if t.WorkspaceID == workspaceID {
			if _, indexed := r.ragIndexedAt[t.ID]; !indexed {
				out = append(out, t)
				if len(out) >= limit {
					break
				}
			}
		}
	}
	return out, nil
}

func (r *fakeTipRepo) MarkRAGIndexed(_ context.Context, tipID string, indexedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ragIndexedAt[tipID] = indexedAt
	return nil
}

// ---------------------------------------------------------------------------
// fakeRAGIndexer — in-memory RAGIndexer for tests
// ---------------------------------------------------------------------------

type fakeRAGIndexer struct {
	mu          sync.Mutex
	indexed     map[string]string // docID → content
	deleted     []string
	deleteOrder []string
	// indexDelay simulates slow indexing for fire-and-forget test.
	indexDelay time.Duration
	// indexCalled receives a token when Index is invoked (buffered, for synchronisation).
	indexCalled chan struct{}
	// searchResults to return from Search (keyed by workspaceID).
	searchResults map[string][]tip.Tip
	// indexErr forces Index to return an error.
	indexErr error
}

func newFakeRAGIndexer() *fakeRAGIndexer {
	return &fakeRAGIndexer{
		indexed:       make(map[string]string),
		searchResults: make(map[string][]tip.Tip),
		indexCalled:   make(chan struct{}, 1),
	}
}

func (r *fakeRAGIndexer) Index(_ context.Context, docID, _ string, content string) error {
	if r.indexDelay > 0 {
		time.Sleep(r.indexDelay)
	}
	select {
	case r.indexCalled <- struct{}{}:
	default:
	}
	if r.indexErr != nil {
		return r.indexErr
	}
	r.mu.Lock()
	r.indexed[docID] = content
	r.mu.Unlock()
	return nil
}

func (r *fakeRAGIndexer) Delete(_ context.Context, docID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleteOrder = append(r.deleteOrder, "rag:"+docID)
	r.deleted = append(r.deleted, docID)
	return nil
}

func (r *fakeRAGIndexer) Search(_ context.Context, workspaceID, _ string, _ int) ([]tip.Tip, error) {
	return r.searchResults[workspaceID], nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func mustTip(workspaceID, content string, cat tip.Category) tip.Tip {
	t, err := tip.NewTip(workspaceID, content, cat)
	if err != nil {
		panic(err)
	}
	return t
}

// ---------------------------------------------------------------------------
// Update tests (CD-KB-TIP-CRUD)
// ---------------------------------------------------------------------------

func TestUpdate_PreservesIdentityAndReindexes(t *testing.T) {
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	svc := NewTipService(repo, rag)
	ctx := context.Background()

	stored, _ := repo.Add(ctx, mustTip("ws-1", "original content", tip.CategoryFunctional))
	createdAt := stored.CreatedAt

	updated, err := svc.Update(ctx, "ws-1", stored.ID, "edited content", tip.CategoryOperational)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.ID != stored.ID {
		t.Errorf("id must be preserved: got %q want %q", updated.ID, stored.ID)
	}
	got, _ := repo.List(ctx, "ws-1", "")
	if len(got) != 1 || got[0].Content != "edited content" || got[0].Category != tip.CategoryOperational {
		t.Fatalf("repo not updated: %+v", got)
	}
	if !got[0].CreatedAt.Equal(createdAt) {
		t.Errorf("created_at must be preserved: got %v want %v", got[0].CreatedAt, createdAt)
	}
	if rag.indexed[stored.ID] != "edited content" {
		t.Errorf("rag must be re-indexed with new content under the same docID, got %q", rag.indexed[stored.ID])
	}
}

func TestUpdate_NotFound(t *testing.T) {
	svc := NewTipService(newFakeTipRepo(), newFakeRAGIndexer())
	if _, err := svc.Update(context.Background(), "ws-1", "ghost", "x", tip.CategoryFunctional); !errors.Is(err, tip.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdate_InvalidCategoryRejected(t *testing.T) {
	repo := newFakeTipRepo()
	svc := NewTipService(repo, newFakeRAGIndexer())
	ctx := context.Background()
	stored, _ := repo.Add(ctx, mustTip("ws-1", "c", tip.CategoryFunctional))
	if _, err := svc.Update(ctx, "ws-1", stored.ID, "new", tip.Category("bogus")); err == nil {
		t.Error("expected error for invalid category")
	}
}

func TestUpdate_DuplicateContentRejected(t *testing.T) {
	repo := newFakeTipRepo()
	svc := NewTipService(repo, newFakeRAGIndexer())
	ctx := context.Background()
	_, _ = repo.Add(ctx, mustTip("ws-1", "existing tip", tip.CategoryFunctional))
	target, _ := repo.Add(ctx, mustTip("ws-1", "another tip", tip.CategoryFunctional))
	if _, err := svc.Update(ctx, "ws-1", target.ID, "existing tip", tip.CategoryFunctional); !errors.Is(err, tip.ErrDuplicateContent) {
		t.Errorf("expected ErrDuplicateContent, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// T01 — Tests for Add
// ---------------------------------------------------------------------------

// TestAdd_Idempotent verifies that a second Add with the same content for the
// same workspace returns the existing tip without error and without creating a
// duplicate repository entry.
func TestAdd_Idempotent(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	svc := NewTipService(repo, rag)
	ctx := context.Background()

	original := mustTip("ws-1", "Always validate inputs at domain boundaries.", tip.CategoryFunctional)
	first, err := svc.Add(ctx, original)
	if err != nil {
		t.Fatalf("first Add: %v", err)
	}

	// Build a second tip with the same content — NewTip generates a new UUID, but
	// the repo should detect the content-hash collision and return the first tip.
	duplicate := mustTip("ws-1", "Always validate inputs at domain boundaries.", tip.CategoryFunctional)
	second, err := svc.Add(ctx, duplicate)
	if err != nil {
		t.Fatalf("second Add: %v", err)
	}

	if second.ID != first.ID {
		t.Errorf("expected idempotent Add to return existing tip ID %q, got %q", first.ID, second.ID)
	}
	if len(repo.tips) != 1 {
		t.Errorf("expected exactly 1 tip in repo, got %d", len(repo.tips))
	}
}

// TestAdd_FireAndForget verifies that Add returns before the RAG indexer
// completes. We inject a delay into the fake indexer and assert that the
// returned tip ID arrives faster than the indexing delay.
func TestAdd_FireAndForget(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	rag.indexDelay = 200 * time.Millisecond // slow indexer
	svc := NewTipService(repo, rag)
	ctx := context.Background()

	t1 := mustTip("ws-2", "Prefer explicit error wrapping with %w.", tip.CategoryOperational)

	start := time.Now()
	stored, err := svc.Add(ctx, t1)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if stored.ID == "" {
		t.Error("expected non-empty tip ID")
	}
	// Add must return well before the 200 ms indexer delay (allow up to 50 ms for scheduling).
	if elapsed >= 100*time.Millisecond {
		t.Errorf("Add took %v; expected fire-and-forget to return faster than indexer delay", elapsed)
	}
}

// ---------------------------------------------------------------------------
// T02 — Delete call-order test
// ---------------------------------------------------------------------------

// TestDelete_RemovesRAGFirst verifies that rag.Delete is called before
// repo.Delete by tracking the global call order across both fakes.
func TestDelete_RemovesRAGFirst(t *testing.T) {
	t.Parallel()

	// Share a single call-log slice between both fakes via closure.
	var callLog []string

	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()

	// Override Delete in both fakes to record call order in the shared log.
	customRepo := &callOrderTipRepo{fakeTipRepo: repo, log: &callLog}
	customRAG := &callOrderRAGIndexer{fakeRAGIndexer: rag, log: &callLog}

	svc := NewTipService(customRepo, customRAG)
	ctx := context.Background()

	// Pre-populate repo with a tip so Delete has something to act on.
	t1 := mustTip("ws-3", "Depend on abstractions, not concretions.", tip.CategoryDecisional)
	repo.tips[t1.ID] = t1

	if err := svc.Delete(ctx, t1.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if len(callLog) < 2 {
		t.Fatalf("expected at least 2 log entries, got %d: %v", len(callLog), callLog)
	}
	if callLog[0] != "rag" {
		t.Errorf("expected first call to be 'rag', got %q; full log: %v", callLog[0], callLog)
	}
	if callLog[1] != "repo" {
		t.Errorf("expected second call to be 'repo', got %q; full log: %v", callLog[1], callLog)
	}
}

// callOrderTipRepo wraps fakeTipRepo and appends "repo" to the shared log on Delete.
type callOrderTipRepo struct {
	*fakeTipRepo
	log *[]string
}

func (r *callOrderTipRepo) Delete(ctx context.Context, tipID string) error {
	*r.log = append(*r.log, "repo")
	return r.fakeTipRepo.Delete(ctx, tipID)
}

// callOrderRAGIndexer wraps fakeRAGIndexer and appends "rag" to the shared log on Delete.
type callOrderRAGIndexer struct {
	*fakeRAGIndexer
	log *[]string
}

func (r *callOrderRAGIndexer) Delete(ctx context.Context, docID string) error {
	*r.log = append(*r.log, "rag")
	return r.fakeRAGIndexer.Delete(ctx, docID)
}

// ---------------------------------------------------------------------------
// T03 — SessionLoad format test
// ---------------------------------------------------------------------------

// TestSessionLoad_Format verifies that SessionLoad returns a string that starts
// with "## Workspace Tips" and contains the category-tagged bullet lines.
func TestSessionLoad_Format(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()

	// Pre-load search results for "ws-4".
	rag.searchResults["ws-4"] = []tip.Tip{
		{ID: "t1", WorkspaceID: "ws-4", Content: "Prefer table-driven tests.", Category: tip.CategoryFunctional},
		{ID: "t2", WorkspaceID: "ws-4", Content: "Document decisions in ADRs.", Category: tip.CategoryDecisional},
	}

	svc := NewTipService(repo, rag)
	ctx := context.Background()

	out, err := svc.SessionLoad(ctx, "ws-4", 5)
	if err != nil {
		t.Fatalf("SessionLoad: %v", err)
	}
	if !strings.HasPrefix(out, "## Workspace Tips") {
		t.Errorf("expected output to start with '## Workspace Tips', got:\n%s", out)
	}
	if !strings.Contains(out, "[functional]") {
		t.Errorf("expected '[functional]' tag in output, got:\n%s", out)
	}
	if !strings.Contains(out, "[decisional]") {
		t.Errorf("expected '[decisional]' tag in output, got:\n%s", out)
	}
}

// TestSessionLoad_EmptyWhenNoTips verifies SessionLoad returns an empty string
// when the RAGIndexer finds no results for the workspace.
func TestSessionLoad_EmptyWhenNoTips(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	svc := NewTipService(repo, rag)

	out, err := svc.SessionLoad(context.Background(), "ws-empty", 5)
	if err != nil {
		t.Fatalf("SessionLoad: %v", err)
	}
	if out != "" {
		t.Errorf("expected empty string for workspace with no tips, got %q", out)
	}
}

// ---------------------------------------------------------------------------
// Additional coverage — BulkLoad, Search, List
// ---------------------------------------------------------------------------

// TestBulkLoad_CountsAddedAndSkipped verifies that BulkLoad correctly
// distinguishes newly inserted tips from idempotent (skipped) duplicates.
func TestBulkLoad_CountsAddedAndSkipped(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	svc := NewTipService(repo, rag)
	ctx := context.Background()

	t1 := mustTip("ws-5", "Keep functions under 20 lines.", tip.CategoryFunctional)
	t2 := mustTip("ws-5", "Review domain events carefully.", tip.CategoryDecisional)

	// First bulk load: both are new.
	added, skipped, err := svc.BulkLoad(ctx, "ws-5", []tip.Tip{t1, t2})
	if err != nil {
		t.Fatalf("BulkLoad first: %v", err)
	}
	if added != 2 || skipped != 0 {
		t.Errorf("first BulkLoad: want added=2 skipped=0, got added=%d skipped=%d", added, skipped)
	}

	// Second bulk load with the same tips: both should be skipped.
	// Re-build tips with the same content (new UUIDs but same hashes).
	t1b := mustTip("ws-5", "Keep functions under 20 lines.", tip.CategoryFunctional)
	t2b := mustTip("ws-5", "Review domain events carefully.", tip.CategoryDecisional)
	added2, skipped2, err2 := svc.BulkLoad(ctx, "ws-5", []tip.Tip{t1b, t2b})
	if err2 != nil {
		t.Fatalf("BulkLoad second: %v", err2)
	}
	if added2 != 0 || skipped2 != 2 {
		t.Errorf("second BulkLoad: want added=0 skipped=2, got added=%d skipped=%d", added2, skipped2)
	}
}

// TestSearch_DelegatesToRAG verifies that Search passes through to the
// RAGIndexer and returns its results unchanged.
func TestSearch_DelegatesToRAG(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()
	rag.searchResults["ws-6"] = []tip.Tip{
		{ID: "x1", WorkspaceID: "ws-6", Content: "Domain events decouple bounded contexts.", Category: tip.CategoryDecisional},
	}
	svc := NewTipService(repo, rag)

	results, err := svc.Search(context.Background(), "ws-6", "decoupling", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
}

// TestDelete_RAGErrorDoesNotBlockRepo verifies that a RAG delete failure is
// tolerated and repository deletion still proceeds.
func TestDelete_RAGErrorDoesNotBlockRepo(t *testing.T) {
	t.Parallel()
	repo := newFakeTipRepo()
	rag := newFakeRAGIndexer()

	errRAG := errors.New("vector store unavailable")
	ragWithErr := &errorRAGIndexer{fakeRAGIndexer: rag, deleteErr: errRAG}

	svc := NewTipService(repo, ragWithErr)
	ctx := context.Background()

	t1 := mustTip("ws-7", "Fail fast on invalid configuration.", tip.CategoryOperational)
	repo.tips[t1.ID] = t1

	// Delete must succeed even though RAG returns an error.
	if err := svc.Delete(ctx, t1.ID); err != nil {
		t.Fatalf("expected Delete to succeed despite RAG error, got: %v", err)
	}
	if _, exists := repo.tips[t1.ID]; exists {
		t.Error("expected tip to be removed from repo")
	}
}

// errorRAGIndexer wraps fakeRAGIndexer and forces Delete to return an error.
type errorRAGIndexer struct {
	*fakeRAGIndexer
	deleteErr error
}

func (r *errorRAGIndexer) Delete(_ context.Context, _ string) error {
	return r.deleteErr
}
