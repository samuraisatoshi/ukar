package guidefactory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

// fakeReviewStore is an in-memory test double for ReviewStore.
type fakeReviewStore struct {
	items map[string]ReviewItem
}

func newFakeReviewStore() *fakeReviewStore {
	return &fakeReviewStore{items: make(map[string]ReviewItem)}
}

func (s *fakeReviewStore) Save(ctx context.Context, item ReviewItem) error {
	s.items[item.ID] = item
	return nil
}

func (s *fakeReviewStore) Get(ctx context.Context, id string) (ReviewItem, error) {
	item, ok := s.items[id]
	if !ok {
		return ReviewItem{}, errors.New("fakeReviewStore: not found")
	}
	return item, nil
}

func (s *fakeReviewStore) UpdateStatus(ctx context.Context, id string, status ReviewStatus, rejectReason string) error {
	item, ok := s.items[id]
	if !ok {
		return errors.New("fakeReviewStore: not found")
	}
	item.Status = status
	item.RejectReason = rejectReason
	s.items[id] = item
	return nil
}

func (s *fakeReviewStore) ListByStatus(ctx context.Context, status ReviewStatus) ([]ReviewItem, error) {
	var out []ReviewItem
	for _, item := range s.items {
		if item.Status == status {
			out = append(out, item)
		}
	}
	return out, nil
}

// fullSectionsMarkdown builds a canonical-format guide with all 5 required
// sections for tool.
func fullSectionsMarkdown(tool string) string {
	return "## " + tool + "\nconteúdo real de overview.\n\n" +
		"## " + tool + "-parameters\nparam real extraído do código.\n\n" +
		"## " + tool + "-example\nexemplo real de chamada.\n\n" +
		"## " + tool + "-errors\nerro real produzido pelo código.\n\n" +
		"## " + tool + "-antipatterns\nuso errado comum.\n"
}

// missingErrorsMarkdown omits the -errors section.
func missingErrorsMarkdown(tool string) string {
	return "## " + tool + "\nconteúdo real de overview.\n\n" +
		"## " + tool + "-parameters\nparam real extraído do código.\n\n" +
		"## " + tool + "-example\nexemplo real de chamada.\n\n" +
		"## " + tool + "-antipatterns\nuso errado comum.\n"
}

func TestLintDraft_AllSectionsPresent_Passes(t *testing.T) {
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}

	result := lintDraft(chunker.NewOracleChunker(), draft)

	if !result.Passed {
		t.Fatalf("Passed = false, want true; issues: %v", result.Issues)
	}
	if len(result.Issues) != 0 {
		t.Errorf("Issues = %v, want empty", result.Issues)
	}
}

func TestLintDraft_MissingErrorsSection_Fails(t *testing.T) {
	draft := Draft{ToolName: "test-tool", Markdown: missingErrorsMarkdown("test-tool")}

	result := lintDraft(chunker.NewOracleChunker(), draft)

	if result.Passed {
		t.Fatal("Passed = true, want false (missing -errors section)")
	}
	found := false
	for _, issue := range result.Issues {
		if strings.Contains(issue, "errors") {
			found = true
		}
	}
	if !found {
		t.Errorf("Issues = %v, want an issue mentioning the missing -errors section", result.Issues)
	}
}

func TestEnqueue_LintPassed_PersistsPendingReview(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}

	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}
	if item.Status != StatusPendingReview {
		t.Errorf("Status = %q, want %q", item.Status, StatusPendingReview)
	}
	if !item.Lint.Passed {
		t.Errorf("Lint.Passed = false, want true; issues: %v", item.Lint.Issues)
	}

	saved, err := store.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("store.Get: unexpected error: %v", err)
	}
	if saved.Status != StatusPendingReview {
		t.Errorf("saved.Status = %q, want %q", saved.Status, StatusPendingReview)
	}
}

func TestEnqueue_LintFailed_StillPersistsPendingReview(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: missingErrorsMarkdown("test-tool")}

	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}
	if item.Status != StatusPendingReview {
		t.Errorf("Status = %q, want %q even with failed lint — item must stay visible in the queue", item.Status, StatusPendingReview)
	}
	if item.Lint.Passed {
		t.Error("Lint.Passed = true, want false")
	}
	if len(item.Lint.Issues) == 0 {
		t.Error("Lint.Issues is empty, want issues describing what's missing")
	}

	saved, err := store.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("store.Get: unexpected error: %v", err)
	}
	if saved.Status != StatusPendingReview {
		t.Errorf("saved.Status = %q, want %q — a failed-lint draft must never be silently dropped", saved.Status, StatusPendingReview)
	}
}

func TestApprove_LintFailed_ReturnsErrLintFailed(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: missingErrorsMarkdown("test-tool")}
	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}

	err = q.Approve(context.Background(), item.ID)
	if !errors.Is(err, ErrLintFailed) {
		t.Fatalf("Approve: err = %v, want ErrLintFailed", err)
	}

	saved, getErr := store.Get(context.Background(), item.ID)
	if getErr != nil {
		t.Fatalf("store.Get: unexpected error: %v", getErr)
	}
	if saved.Status != StatusPendingReview {
		t.Errorf("saved.Status = %q, want unchanged %q after a refused approve", saved.Status, StatusPendingReview)
	}
}

func TestApprove_LintPassed_TransitionsToApproved(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}
	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}

	if err := q.Approve(context.Background(), item.ID); err != nil {
		t.Fatalf("Approve: unexpected error: %v", err)
	}

	saved, err := store.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("store.Get: unexpected error: %v", err)
	}
	if saved.Status != StatusApproved {
		t.Errorf("saved.Status = %q, want %q", saved.Status, StatusApproved)
	}
}

func TestReject_AlwaysAllowedEvenWithPassedLint(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}
	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}

	const reason = "conteúdo incorreto apesar do formato ok"
	if err := q.Reject(context.Background(), item.ID, reason); err != nil {
		t.Fatalf("Reject: unexpected error: %v", err)
	}

	saved, err := store.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("store.Get: unexpected error: %v", err)
	}
	if saved.Status != StatusRejected {
		t.Errorf("saved.Status = %q, want %q", saved.Status, StatusRejected)
	}
	if saved.RejectReason != reason {
		t.Errorf("saved.RejectReason = %q, want %q", saved.RejectReason, reason)
	}
}

func TestList_DelegatesToStoreListByStatus(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}
	item, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}

	items, err := q.List(context.Background(), StatusPendingReview)
	if err != nil {
		t.Fatalf("List: unexpected error: %v", err)
	}
	if len(items) != 1 || items[0].ID != item.ID {
		t.Errorf("List = %+v, want single item %q", items, item.ID)
	}
}

func TestNewReviewID_UniqueAcrossCalls(t *testing.T) {
	store := newFakeReviewStore()
	q := NewReviewQueue(store, chunker.NewOracleChunker())
	draft := Draft{ToolName: "test-tool", Markdown: fullSectionsMarkdown("test-tool")}

	first, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}
	second, err := q.Enqueue(context.Background(), draft)
	if err != nil {
		t.Fatalf("Enqueue: unexpected error: %v", err)
	}

	if first.ID == second.ID {
		t.Errorf("ID collision: both enqueues got %q", first.ID)
	}
}

