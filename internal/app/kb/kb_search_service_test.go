package kbapp_test

import (
	"context"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

// ── fakeLinkReader — no semantic links, isolates BFS to the vector seeds ──────

type fakeLinkReader struct{}

func (fakeLinkReader) ListBySource(_ context.Context, _, _, _ string) ([]*memory.SemanticLink, error) {
	return nil, nil
}

func (fakeLinkReader) ListByTarget(_ context.Context, _, _, _ string) ([]*memory.SemanticLink, error) {
	return nil, nil
}

// ── KBSearchService.Search tag filter tests (CD-KB-SEARCH-TAG-FILTER) ─────────
//
// KBSearchService (BFS-augmented search) is the ACTUAL production path behind
// workspace.kb-search — the HTTP handler always prefers it when GraphSearch is
// wired, which composition root does unconditionally today. KBService.Search
// (tested in kb_service_test.go) is a fallback that is currently unreachable.

// TestKBSearchService_NoTags_UnchangedBehavior verifies that omitting tags
// leaves the vector-seed search bound at `limit` (no oversampling) and
// returns entries regardless of their tags.
func TestKBSearchService_NoTags_UnchangedBehavior(t *testing.T) {
	repo := newFakeKBRepo()
	repo.entries["kb-a"] = kb.KBEntry{ID: "kb-a", Tags: []string{"design-decision"}}
	rag := &fakeRAGIndexer{searchIDs: []string{"kb-a"}}
	svc := kbapp.NewKBSearchService(repo, rag, fakeLinkReader{}, nil)

	result, err := svc.Search(context.Background(), "ws", "q", 2, 5, nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rag.gotSearchK != 5 {
		t.Errorf("got vector-seed k=%d, want unchanged limit=5 (no oversample without tags)", rag.gotSearchK)
	}
	if len(result.Matches) != 1 || result.Matches[0].Entry.ID != "kb-a" {
		t.Errorf("got %+v, want a single match for kb-a regardless of its tags", result.Matches)
	}
}

// TestKBSearchService_WithTags_FiltersOutOfScopeMatches verifies that a
// vector-seed entry lacking the requested tag is excluded from the final
// matches, while a tagged one is kept.
func TestKBSearchService_WithTags_FiltersOutOfScopeMatches(t *testing.T) {
	repo := newFakeKBRepo()
	repo.entries["kb-in-scope"] = kb.KBEntry{ID: "kb-in-scope", Tags: []string{"adhoc", "path:a.sh"}}
	repo.entries["kb-out-of-scope"] = kb.KBEntry{ID: "kb-out-of-scope", Tags: []string{"design-decision"}}
	rag := &fakeRAGIndexer{searchIDs: []string{"kb-in-scope", "kb-out-of-scope"}}
	svc := kbapp.NewKBSearchService(repo, rag, fakeLinkReader{}, nil)

	result, err := svc.Search(context.Background(), "ws", "q", 2, 5, []string{"adhoc"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Matches) != 1 || result.Matches[0].Entry.ID != "kb-in-scope" {
		t.Errorf("got %+v, want exactly one match (kb-in-scope)", result.Matches)
	}
}

// TestKBSearchService_WithTags_OversamplesVectorSeedSearch verifies that
// requesting tags widens the vector-seed search bound by
// kbSearchOversampleFactor, compensating for post-filtering.
func TestKBSearchService_WithTags_OversamplesVectorSeedSearch(t *testing.T) {
	repo := newFakeKBRepo()
	rag := &fakeRAGIndexer{}
	svc := kbapp.NewKBSearchService(repo, rag, fakeLinkReader{}, nil)

	if _, err := svc.Search(context.Background(), "ws", "q", 2, 5, []string{"adhoc"}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if rag.gotSearchK != 20 {
		t.Errorf("got vector-seed k=%d, want oversampled 5*4=20 when tags are given", rag.gotSearchK)
	}
}
