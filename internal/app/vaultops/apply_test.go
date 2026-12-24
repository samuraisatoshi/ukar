
package vaultops

import "testing"

func TestApplyProposal_DeleteAndReplace(t *testing.T) {
	doc := "line1\nline2\nline3\nline4\nline5"
	items := []ProposalItem{
		{StartLine: 2, EndLine: 2}, // delete line2
		{StartLine: 4, EndLine: 5, Replacement: "condensed"}, // replace lines 4-5
	}
	got := ApplyProposal(doc, items)
	want := "line1\nline3\ncondensed"
	if got != want {
		t.Fatalf("ApplyProposal() = %q, want %q", got, want)
	}
}

func TestApplyProposal_OutOfBoundsSkipped(t *testing.T) {
	doc := "a\nb\nc"
	items := []ProposalItem{
		{StartLine: 0, EndLine: 1},  // invalid start
		{StartLine: 2, EndLine: 10}, // end beyond doc
		{StartLine: 3, EndLine: 2},  // end before start
	}
	got := ApplyProposal(doc, items)
	if got != doc {
		t.Fatalf("ApplyProposal() = %q, want unchanged %q", got, doc)
	}
}

func TestApplyProposal_NoItems(t *testing.T) {
	doc := "a\nb\nc"
	if got := ApplyProposal(doc, nil); got != doc {
		t.Fatalf("ApplyProposal(nil) = %q, want unchanged %q", got, doc)
	}
}

func TestNarrativeSections(t *testing.T) {
	secs := NarrativeSections(mixedScopeDoc)
	if len(secs) != 2 {
		t.Fatalf("NarrativeSections() returned %d sections, want 2 (Decisão, Riscos): %+v", len(secs), secs)
	}
	var headings []string
	for _, s := range secs {
		headings = append(headings, s.Heading)
	}
	wantHeadings := map[string]bool{"Decisão": true, "Riscos": true}
	for _, h := range headings {
		if !wantHeadings[h] {
			t.Errorf("unexpected narrative heading %q", h)
		}
	}
	if len(headings) != len(wantHeadings) {
		t.Errorf("headings = %v, want exactly %v", headings, wantHeadings)
	}
}

