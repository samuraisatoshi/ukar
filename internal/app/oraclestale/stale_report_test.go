package oraclestale

import (
	"context"
	"testing"
	"time"
)

// countingRelatedTools wraps a static guide_doc_id -> tool_names map and
// counts calls to ListGuideRelatedTools, so tests can assert Report fetches
// it exactly once regardless of how many tools are needs_review.
type countingRelatedTools struct {
	data  map[string][]string
	calls int
}

func (c *countingRelatedTools) ListGuideRelatedTools(_ context.Context) (map[string][]string, error) {
	c.calls++
	return c.data, nil
}

func newSeededStore(rows ...GuideStatus) *fakeStore {
	s := newFakeStore()
	for _, r := range rows {
		s.rows[r.ToolName] = r
	}
	return s
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestStaleReportService_Report_AttachesGuideDocIDsAndSortsMostRecentFirst(t *testing.T) {
	ctx := context.Background()
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(24 * time.Hour)

	store := newSeededStore(
		GuideStatus{ToolName: "tool.x", Status: StatusNeedsReview, LastCommitSHA: "sha1", LastCommitFiles: []string{"a.go"}, MarkedAt: older},
		GuideStatus{ToolName: "tool.y", Status: StatusNeedsReview, LastCommitSHA: "sha2", LastCommitFiles: []string{"b.go"}, MarkedAt: newer},
	)
	tracker := NewStatusTracker(store, fakeRelatedTools{})
	guides := &countingRelatedTools{data: map[string][]string{
		"guide-a": {"tool.x", "tool.y"},
		"guide-b": {"tool.x"},
	}}
	svc := NewStaleReportService(tracker, guides)

	report, err := svc.Report(ctx)
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report.TotalNeedsReview != 2 {
		t.Fatalf("TotalNeedsReview = %d, want 2", report.TotalNeedsReview)
	}
	if len(report.Entries) != 2 {
		t.Fatalf("len(Entries) = %d, want 2", len(report.Entries))
	}
	if report.Entries[0].ToolName != "tool.y" {
		t.Errorf("Entries[0].ToolName = %q, want tool.y (most recent MarkedAt first)", report.Entries[0].ToolName)
	}
	if report.Entries[1].ToolName != "tool.x" {
		t.Errorf("Entries[1].ToolName = %q, want tool.x", report.Entries[1].ToolName)
	}

	xEntry := report.Entries[1]
	if xEntry.LastCommitSHA != "sha1" || !sameStrings(xEntry.LastCommitFiles, []string{"a.go"}) {
		t.Errorf("tool.x commit evidence not preserved: %+v", xEntry)
	}
	if !sameStrings(xEntry.GuideDocIDs, []string{"guide-a", "guide-b"}) {
		t.Errorf("tool.x GuideDocIDs = %v, want [guide-a guide-b]", xEntry.GuideDocIDs)
	}

	yEntry := report.Entries[0]
	if !sameStrings(yEntry.GuideDocIDs, []string{"guide-a"}) {
		t.Errorf("tool.y GuideDocIDs = %v, want [guide-a]", yEntry.GuideDocIDs)
	}
}

func TestStaleReportService_Report_ToolWithNoGuideCitingItYieldsEmptyGuideDocIDs(t *testing.T) {
	ctx := context.Background()
	store := newSeededStore(
		GuideStatus{ToolName: "tool.orphan", Status: StatusNeedsReview, LastCommitSHA: "sha3", MarkedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	)
	tracker := NewStatusTracker(store, fakeRelatedTools{})
	guides := &countingRelatedTools{data: map[string][]string{
		"guide-a": {"tool.other"},
	}}
	svc := NewStaleReportService(tracker, guides)

	report, err := svc.Report(ctx)
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(report.Entries))
	}
	if len(report.Entries[0].GuideDocIDs) != 0 {
		t.Errorf("GuideDocIDs = %v, want empty", report.Entries[0].GuideDocIDs)
	}
}

func TestStaleReportService_Report_CallsListGuideRelatedToolsExactlyOnce(t *testing.T) {
	ctx := context.Background()
	store := newSeededStore(
		GuideStatus{ToolName: "tool.a", Status: StatusNeedsReview, MarkedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		GuideStatus{ToolName: "tool.b", Status: StatusNeedsReview, MarkedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		GuideStatus{ToolName: "tool.c", Status: StatusNeedsReview, MarkedAt: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)},
	)
	tracker := NewStatusTracker(store, fakeRelatedTools{})
	guides := &countingRelatedTools{data: map[string][]string{}}
	svc := NewStaleReportService(tracker, guides)

	if _, err := svc.Report(ctx); err != nil {
		t.Fatalf("Report: %v", err)
	}
	if guides.calls != 1 {
		t.Errorf("ListGuideRelatedTools calls = %d, want 1", guides.calls)
	}
}

