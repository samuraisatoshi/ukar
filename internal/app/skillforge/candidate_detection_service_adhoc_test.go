// candidate_detection_service_adhoc_test.go — tag-scoping coverage
// (CD-SKILLFORGE-DETECTION-TAG-SCOPE), split out of
// candidate_detection_service_test.go to stay under the 550 LOC/file limit.
// Reuses the fakes (fakeSearcher, fakeReader, fakeLLM, fakeStore, mustEntry)
// defined there — same package, no import needed.
package skillforgeapp_test

import (
	"context"
	"testing"

	skillforgeapp "github.com/samuraisatoshi/ukar/internal/app/skillforge"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// mustAdhocEntry is mustEntry with the "adhoc" tag set, for CD-SKILLFORGE-DETECTION-TAG-SCOPE.
func mustAdhocEntry(id, problem, solution string) kb.KBEntry {
	e := mustEntry(id, problem, solution)
	e.Tags = []string{"adhoc"}
	return e
}

// TestDetect_AdhocEntry_OutOfScopeHit_SkippedWithoutLLMCall covers the card's
// 1st acceptance scenario: an "adhoc"-tagged entry's embedding hit against a
// non-"adhoc" entry must never reach the LLM judge (no budget spent, no
// candidate) — detection stays scoped to same-domain comparisons.
func TestDetect_AdhocEntry_OutOfScopeHit_SkippedWithoutLLMCall(t *testing.T) {
	unrelated := mustEntry("kb-unrelated", "oracle frontmatter parses YAML block wrong", "use list format")
	search := &fakeSearcher{hits: []string{"kb-unrelated:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-unrelated": unrelated}}
	llm := &fakeLLM{samePattern: true, confidence: 0.99} // would confirm if ever judged
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	entry := mustAdhocEntry("kb-adhoc-1", "script ad-hoc pra limpar cache do build", "rm -rf .cache && rebuild")
	if err := svc.Detect(context.Background(), entry); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}
	if llm.calls != 0 {
		t.Fatalf("got %d llm calls, want 0 — out-of-scope hit must never spend the judgment budget", llm.calls)
	}
	if len(store.candidates) != 0 {
		t.Fatalf("got %d candidates, want 0 — out-of-scope hit must never create a candidate", len(store.candidates))
	}
}

// TestDetect_AdhocEntry_InScopeHit_JudgesAndCreatesCandidate covers the card's
// 1st acceptance scenario's positive case: two "adhoc"-tagged entries whose
// embedding hit each other still go through the LLM judge and, on
// confirmation, produce a candidate exactly like the untagged path.
func TestDetect_AdhocEntry_InScopeHit_JudgesAndCreatesCandidate(t *testing.T) {
	a := mustAdhocEntry("kb-adhoc-a", "script ad-hoc pra limpar cache do build", "rm -rf .cache && rebuild")
	search := &fakeSearcher{hits: []string{"kb-adhoc-a:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-adhoc-a": a}}
	llm := &fakeLLM{samePattern: true, confidence: 0.9}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	b := mustAdhocEntry("kb-adhoc-b", "cache do build corrompido, precisa limpar manualmente", "rm -rf .cache && rebuild")
	if err := svc.Detect(context.Background(), b); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}
	if llm.calls != 1 {
		t.Fatalf("got %d llm calls, want exactly 1 — in-scope hit must be judged", llm.calls)
	}
	if len(store.candidates) != 1 {
		t.Fatalf("got %d candidates, want exactly 1 confirmed candidate", len(store.candidates))
	}
}

// TestDetect_AdhocEntry_OversamplesSearchK verifies the search is widened by
// adhocOversampleFactor exactly when the entry carries the "adhoc" tag, and
// left at candidateSearchK otherwise — the compensation for post-filtering by
// tag without starving the judgment budget.
func TestDetect_AdhocEntry_OversamplesSearchK(t *testing.T) {
	search := &fakeSearcher{hits: nil}
	svc := skillforgeapp.NewCandidateDetectionService(search, &fakeReader{entries: map[string]kb.KBEntry{}}, &fakeLLM{}, &fakeStore{}, nil)
	svc.SetRepoRoot(t.TempDir())

	if err := svc.Detect(context.Background(), mustEntry("kb-plain", "p", "s")); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if search.gotK != 3 {
		t.Fatalf("got k=%d for a non-adhoc entry, want unchanged candidateSearchK=3", search.gotK)
	}

	if err := svc.Detect(context.Background(), mustAdhocEntry("kb-adhoc", "p", "s")); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if search.gotK != 12 {
		t.Fatalf("got k=%d for an adhoc entry, want oversampled candidateSearchK*adhocOversampleFactor=12", search.gotK)
	}
}

// TestDetect_AdhocEntry_MixedHits_OnlyInScopeConsumesJudgmentBudget covers the
// interaction between oversampling and the candidateSearchK judgment cap: out
// of several oversampled hits, only the "adhoc"-tagged ones are judged, and
// judgment stops once candidateSearchK of THOSE have been spent — mirroring
// production where oversampled hits can be a mix of in- and out-of-scope.
func TestDetect_AdhocEntry_MixedHits_OnlyInScopeConsumesJudgmentBudget(t *testing.T) {
	unrelated1 := mustEntry("kb-u1", "unrelated 1", "s")
	unrelated2 := mustEntry("kb-u2", "unrelated 2", "s")
	adhocOlder := mustAdhocEntry("kb-adhoc-older", "script ad-hoc pra limpar cache", "rm -rf .cache")

	search := &fakeSearcher{hits: []string{"kb-u1:problem", "kb-adhoc-older:problem", "kb-u2:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{
		"kb-u1": unrelated1, "kb-u2": unrelated2, "kb-adhoc-older": adhocOlder,
	}}
	llm := &fakeLLM{samePattern: true, confidence: 0.9}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	newer := mustAdhocEntry("kb-adhoc-newer", "cache corrompido, limpar", "rm -rf .cache")
	if err := svc.Detect(context.Background(), newer); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if llm.calls != 1 {
		t.Fatalf("got %d llm calls, want exactly 1 — only the single in-scope hit among 3 oversampled hits", llm.calls)
	}
	if len(store.candidates) != 1 {
		t.Fatalf("got %d candidates, want exactly 1", len(store.candidates))
	}
}
