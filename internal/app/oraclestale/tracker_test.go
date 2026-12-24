package oraclestale

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
)

// fakeStore is an in-memory GuideStatusStore for tests. The concrete
// Postgres adapter lands in a later stage of this epic.
type fakeStore struct {
	mu   sync.Mutex
	rows map[string]GuideStatus
}

func newFakeStore() *fakeStore {
	return &fakeStore{rows: make(map[string]GuideStatus)}
}

func (f *fakeStore) Upsert(_ context.Context, s GuideStatus) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[s.ToolName] = s
	return nil
}

func (f *fakeStore) Get(_ context.Context, toolName string) (GuideStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.rows[toolName]
	if !ok {
		return GuideStatus{}, fmt.Errorf("fakeStore: not found: %s", toolName)
	}
	return s, nil
}

func (f *fakeStore) ListByStatus(_ context.Context, status string) ([]GuideStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []GuideStatus
	for _, s := range f.rows {
		if string(s.Status) == status {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ToolName < out[j].ToolName })
	return out, nil
}

// fakeRelatedTools is a static RelatedToolsSource for tests.
type fakeRelatedTools struct {
	data map[string][]string
}

func (f fakeRelatedTools) ListGuideRelatedTools(_ context.Context) (map[string][]string, error) {
	return f.data, nil
}

func TestMarkNeedsReview_ExpandsOneLevelAcrossSharedGuide(t *testing.T) {
	ctx := context.Background()
	guides := fakeRelatedTools{data: map[string][]string{
		"guide-a": {"tool.x", "tool.y"},
		"guide-b": {"tool.y", "tool.z"},
	}}
	store := newFakeStore()
	tracker := NewStatusTracker(store, guides)

	if err := tracker.MarkNeedsReview(ctx, []string{"tool.x"}, "sha1", []string{"handler.go"}); err != nil {
		t.Fatalf("MarkNeedsReview: %v", err)
	}

	// tool.x is the seed; tool.y shares guide-a with it, so both must be
	// needs_review. tool.z only shares guide-b with tool.y (a tool that was
	// itself pulled in by expansion, not an original seed) — one level of
	// expansion stops there, so tool.z must NOT be marked.
	for _, tool := range []string{"tool.x", "tool.y"} {
		got, err := tracker.Get(ctx, tool)
		if err != nil {
			t.Fatalf("Get(%q): %v", tool, err)
		}
		if got.Status != StatusNeedsReview {
			t.Errorf("Get(%q).Status = %q, want %q", tool, got.Status, StatusNeedsReview)
		}
		if got.LastCommitSHA != "sha1" {
			t.Errorf("Get(%q).LastCommitSHA = %q, want sha1", tool, got.LastCommitSHA)
		}
	}
	if _, err := tracker.Get(ctx, "tool.z"); err == nil {
		t.Errorf("Get(tool.z) unexpectedly found a row — one-level expansion must not reach it")
	}

	list, err := tracker.ListNeedsReview(ctx)
	if err != nil {
		t.Fatalf("ListNeedsReview: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("ListNeedsReview len = %d, want 2 (%+v)", len(list), list)
	}
}

func TestMarkNeedsReview_ToolWithNoRelatedGuideMarksOnlyItself(t *testing.T) {
	ctx := context.Background()
	guides := fakeRelatedTools{data: map[string][]string{
		"guide-a": {"tool.other"},
	}}
	store := newFakeStore()
	tracker := NewStatusTracker(store, guides)

	if err := tracker.MarkNeedsReview(ctx, []string{"tool.lonely"}, "sha2", nil); err != nil {
		t.Fatalf("MarkNeedsReview: %v", err)
	}

	got, err := tracker.Get(ctx, "tool.lonely")
	if err != nil {
		t.Fatalf("Get(tool.lonely): %v", err)
	}
	if got.Status != StatusNeedsReview {
		t.Errorf("Get(tool.lonely).Status = %q, want %q", got.Status, StatusNeedsReview)
	}
	if _, err := tracker.Get(ctx, "tool.other"); err == nil {
		t.Errorf("Get(tool.other) unexpectedly found a row — unrelated guide must not be touched")
	}
}

func TestResolve_MarksToolBackToOK(t *testing.T) {
	ctx := context.Background()
	guides := fakeRelatedTools{data: map[string][]string{"guide-a": {"tool.x"}}}
	store := newFakeStore()
	tracker := NewStatusTracker(store, guides)

	if err := tracker.MarkNeedsReview(ctx, []string{"tool.x"}, "sha1", []string{"handler.go"}); err != nil {
		t.Fatalf("MarkNeedsReview: %v", err)
	}
	if err := tracker.Resolve(ctx, "tool.x"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	got, err := tracker.Get(ctx, "tool.x")
	if err != nil {
		t.Fatalf("Get(tool.x): %v", err)
	}
	if got.Status != StatusOK {
		t.Errorf("Get(tool.x).Status = %q, want %q", got.Status, StatusOK)
	}
	if got.LastCommitSHA != "sha1" {
		t.Errorf("Get(tool.x).LastCommitSHA = %q, want sha1 (should be preserved across Resolve)", got.LastCommitSHA)
	}
}

func TestResolve_NoPriorRecordCreatesOKRow(t *testing.T) {
	ctx := context.Background()
	guides := fakeRelatedTools{data: map[string][]string{}}
	store := newFakeStore()
	tracker := NewStatusTracker(store, guides)

	if err := tracker.Resolve(ctx, "tool.never-marked"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	got, err := tracker.Get(ctx, "tool.never-marked")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusOK {
		t.Errorf("Status = %q, want %q", got.Status, StatusOK)
	}
}
