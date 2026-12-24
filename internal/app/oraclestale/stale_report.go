// Package oraclestale — stale_report.go
package oraclestale

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// StaleReportEntry is one needs_review tool plus the evidence a reviewer
// needs to act on it: the commit that triggered it and every guide (by
// doc_id) whose related_tools currently cites this tool.
type StaleReportEntry struct {
	ToolName        string
	GuideDocIDs     []string
	LastCommitSHA   string
	LastCommitFiles []string
	MarkedAt        time.Time
}

// StaleReport is the aggregated needs_review queue.
type StaleReport struct {
	Entries          []StaleReportEntry
	TotalNeedsReview int
}

// StaleReportService turns StatusTracker's needs_review rows into a report a
// human/agent can act on, cross-referencing each stale tool against the
// guides that document it.
type StaleReportService struct {
	tracker *StatusTracker
	guides  RelatedToolsSource
}

// NewStaleReportService wires a StaleReportService.
func NewStaleReportService(tracker *StatusTracker, guides RelatedToolsSource) *StaleReportService {
	return &StaleReportService{tracker: tracker, guides: guides}
}

// Report lists every needs_review tool with the guides documenting it,
// ordered most-recently-marked first — that's the order a reviewer actually
// wants to work the queue in. ListGuideRelatedTools is fetched exactly once
// and inverted in memory, regardless of how many tools are needs_review. A
// tool with no guide currently citing it (guide deleted or related_tools
// edited since) gets an empty GuideDocIDs — that's a valid state, not an
// error.
func (s *StaleReportService) Report(ctx context.Context) (StaleReport, error) {
	statuses, err := s.tracker.ListNeedsReview(ctx)
	if err != nil {
		return StaleReport{}, fmt.Errorf("oraclestale: list needs review: %w", err)
	}

	guideRelated, err := s.guides.ListGuideRelatedTools(ctx)
	if err != nil {
		return StaleReport{}, fmt.Errorf("oraclestale: list guide related tools: %w", err)
	}
	toolGuides := invertGuideRelatedTools(guideRelated)

	entries := make([]StaleReportEntry, 0, len(statuses))
	for _, st := range statuses {
		entries = append(entries, StaleReportEntry{
			ToolName:        st.ToolName,
			GuideDocIDs:     toolGuides[st.ToolName],
			LastCommitSHA:   st.LastCommitSHA,
			LastCommitFiles: st.LastCommitFiles,
			MarkedAt:        st.MarkedAt,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].MarkedAt.Equal(entries[j].MarkedAt) {
			return entries[i].ToolName < entries[j].ToolName
		}
		return entries[i].MarkedAt.After(entries[j].MarkedAt)
	})

	return StaleReport{Entries: entries, TotalNeedsReview: len(entries)}, nil
}

// invertGuideRelatedTools flips guide_doc_id -> []tool_name into
// tool_name -> []guide_doc_id, sorting each tool's guide list for
// deterministic output.
func invertGuideRelatedTools(guideRelated map[string][]string) map[string][]string {
	out := make(map[string][]string, len(guideRelated))
	for guideDocID, tools := range guideRelated {
		for _, tool := range tools {
			out[tool] = append(out[tool], guideDocID)
		}
	}
	for tool := range out {
		sort.Strings(out[tool])
	}
	return out
}

