package kbapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

// escFakeKBRepo is a minimal kb.KBRepository double with a functional List
// (filters by workspaceID/status) — local to this file to avoid depending on
// kbapp_test's fakeKBRepo, whose List is a dumb nil stub unsuited to Scan.
type escFakeKBRepo struct{ entries []kb.KBEntry }

func (r *escFakeKBRepo) Add(_ context.Context, e kb.KBEntry) (kb.KBEntry, error) { return e, nil }
func (r *escFakeKBRepo) Get(_ context.Context, id string) (kb.KBEntry, error) {
	for _, e := range r.entries {
		if e.ID == id {
			return e, nil
		}
	}
	return kb.KBEntry{}, kb.ErrNotFound
}
func (r *escFakeKBRepo) List(_ context.Context, workspaceID string, status kb.KBStatus, _ []string) ([]kb.KBEntry, error) {
	out := make([]kb.KBEntry, 0, len(r.entries))
	for _, e := range r.entries {
		if e.WorkspaceID != workspaceID {
			continue
		}
		if status != "" && e.Status != status {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
func (r *escFakeKBRepo) Update(_ context.Context, _ kb.KBEntry) error         { return nil }
func (r *escFakeKBRepo) Delete(_ context.Context, _ string) error            { return nil }
func (r *escFakeKBRepo) Publish(_ context.Context, _ string) error           { return nil }
func (r *escFakeKBRepo) Deprecate(_ context.Context, _ string) error         { return nil }
func (r *escFakeKBRepo) Search(_ context.Context, _, _ string) ([]kb.KBEntry, error) {
	return nil, nil
}
func (r *escFakeKBRepo) GetUnindexed(_ context.Context, _ string, _ int) ([]kb.KBEntry, error) {
	return nil, nil
}
func (r *escFakeKBRepo) MarkRAGIndexed(_ context.Context, _ string, _ time.Time) error { return nil }

// escFakeLinkReader is a minimal memory.SemanticLinkReader double.
type escFakeLinkReader struct {
	// bySource maps "sourceType|sourceID" to the links from that source.
	bySource map[string][]*memory.SemanticLink
}

func newEscFakeLinkReader() *escFakeLinkReader {
	return &escFakeLinkReader{bySource: map[string][]*memory.SemanticLink{}}
}
func (r *escFakeLinkReader) key(sourceType, sourceID string) string { return sourceType + "|" + sourceID }
func (r *escFakeLinkReader) addEscalated(kbID string) {
	r.bySource[r.key("kb_entry", kbID)] = append(r.bySource[r.key("kb_entry", kbID)],
		&memory.SemanticLink{SourceType: "kb_entry", SourceID: kbID, Kind: "ESCALATED_TO"})
}
func (r *escFakeLinkReader) ListBySource(_ context.Context, _, sourceType, sourceID string) ([]*memory.SemanticLink, error) {
	return r.bySource[r.key(sourceType, sourceID)], nil
}
func (r *escFakeLinkReader) ListByTarget(_ context.Context, _, _, _ string) ([]*memory.SemanticLink, error) {
	return nil, nil
}

func qualifyingEntry(id string) kb.KBEntry {
	return kb.KBEntry{
		ID: id, WorkspaceID: "WS-1", Status: kb.KBPublished,
		Confidence: 0.9, SuccessCount: 3, NeedsReview: false,
	}
}

func TestEscalationCandidateService_Scan_QualifiesAndNew(t *testing.T) {
	repo := &escFakeKBRepo{entries: []kb.KBEntry{qualifyingEntry("KB-1")}}
	links := newEscFakeLinkReader()
	svc := NewEscalationCandidateService(repo, links)

	got, err := svc.Scan(context.Background(), "WS-1")
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(got) != 1 || got[0].KBID != "KB-1" {
		t.Fatalf("got %+v, want 1 candidate KB-1", got)
	}
}

func TestEscalationCandidateService_Scan_QualifiesButAlreadyEscalated(t *testing.T) {
	repo := &escFakeKBRepo{entries: []kb.KBEntry{qualifyingEntry("KB-1")}}
	links := newEscFakeLinkReader()
	links.addEscalated("KB-1")
	svc := NewEscalationCandidateService(repo, links)

	got, err := svc.Scan(context.Background(), "WS-1")
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, want 0 (already escalated)", got)
	}
}

func TestEscalationCandidateService_Scan_DoesNotQualify(t *testing.T) {
	tests := []struct {
		name  string
		entry kb.KBEntry
	}{
		{"low confidence", kb.KBEntry{ID: "KB-2", WorkspaceID: "WS-1", Status: kb.KBPublished, Confidence: 0.5, SuccessCount: 3}},
		{"low success count", kb.KBEntry{ID: "KB-3", WorkspaceID: "WS-1", Status: kb.KBPublished, Confidence: 0.9, SuccessCount: 1}},
		{"needs review", kb.KBEntry{ID: "KB-4", WorkspaceID: "WS-1", Status: kb.KBPublished, Confidence: 0.9, SuccessCount: 3, NeedsReview: true}},
		{"draft status", kb.KBEntry{ID: "KB-5", WorkspaceID: "WS-1", Status: kb.KBDraft, Confidence: 0.9, SuccessCount: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &escFakeKBRepo{entries: []kb.KBEntry{tt.entry}}
			svc := NewEscalationCandidateService(repo, newEscFakeLinkReader())
			got, err := svc.Scan(context.Background(), "WS-1")
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			if len(got) != 0 {
				t.Fatalf("got %+v, want 0 candidates", got)
			}
		})
	}
}
