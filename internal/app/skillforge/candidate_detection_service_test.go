package skillforgeapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	skillforgeapp "github.com/samuraisatoshi/ukar/internal/app/skillforge"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

// ── fakeSearcher (SimilaritySearcher) ──────────────────────────────────────────

type fakeSearcher struct {
	hits []string
	err  error
	gotK int
}

func (f *fakeSearcher) Search(_ context.Context, _, _ string, k int) ([]string, error) {
	f.gotK = k
	return f.hits, f.err
}

// ── fakeReader (EntryReader) ───────────────────────────────────────────────

type fakeReader struct {
	entries map[string]kb.KBEntry
}

func (f *fakeReader) Get(_ context.Context, id string) (kb.KBEntry, error) {
	e, ok := f.entries[id]
	if !ok {
		return kb.KBEntry{}, kb.ErrNotFound
	}
	return e, nil
}

// ── fakeLLM (inference.LocalInference) ──────────────────────────────────────

type fakeLLM struct {
	samePattern bool
	confidence  float64
	err         error
	calls       int
}

func (f *fakeLLM) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	body, _ := json.Marshal(map[string]any{"same_pattern": f.samePattern, "confidence": f.confidence})
	return string(body), nil
}

// ── fakeNoteAdder (NoteAdder) ───────────────────────────────────────────────

type noteCall struct {
	workspaceID, sessionID, content string
	noteType                        ctxdomain.NoteType
	tags                            []string
}

type fakeNoteAdder struct {
	calls []noteCall
	err   error
}

func (f *fakeNoteAdder) AddNote(_ context.Context, workspaceID, sessionID, content string, noteType ctxdomain.NoteType, tags []string) (ctxdomain.Note, error) {
	f.calls = append(f.calls, noteCall{workspaceID: workspaceID, sessionID: sessionID, content: content, noteType: noteType, tags: tags})
	if f.err != nil {
		return ctxdomain.Note{}, f.err
	}
	return ctxdomain.Note{WorkspaceID: workspaceID, SessionID: sessionID, Content: content, Type: noteType, Tags: tags}, nil
}

// ── fakeStore (skillforge.Store) ───────────────────────────────────────────
//
// Mirrors the real Postgres adapter's contract: CreateCandidate rejects a
// trigger_phrase_hash collision (ErrCandidateAlreadyExists), IncrementCandidate
// is idempotent per KB entry ID, FindCandidateByKBEntryID scans SourceKBIDs.

type fakeStore struct {
	candidates map[string]skillforge.SkillCandidate
}

func (f *fakeStore) ensure() {
	if f.candidates == nil {
		f.candidates = make(map[string]skillforge.SkillCandidate)
	}
}

func (f *fakeStore) CreateCandidate(_ context.Context, c skillforge.SkillCandidate) error {
	f.ensure()
	for _, existing := range f.candidates {
		if existing.TriggerPhraseHash == c.TriggerPhraseHash {
			return skillforge.ErrCandidateAlreadyExists
		}
	}
	f.candidates[c.ID] = c
	return nil
}

func (f *fakeStore) IncrementCandidate(_ context.Context, id, newKBID, newCardID string) error {
	f.ensure()
	c, ok := f.candidates[id]
	if !ok {
		return skillforge.ErrCandidateNotFound
	}
	if containsString(c.SourceKBIDs, newKBID) {
		return nil // idempotent no-op: already recorded
	}
	c.SourceKBIDs = append(append([]string{}, c.SourceKBIDs...), newKBID)
	if newCardID != "" && !containsString(c.SourceCardIDs, newCardID) {
		c.SourceCardIDs = append(append([]string{}, c.SourceCardIDs...), newCardID)
	}
	c.ReuseCount++
	f.candidates[id] = c
	return nil
}

func (f *fakeStore) FindCandidateByKBEntryID(_ context.Context, kbEntryID string) (skillforge.SkillCandidate, error) {
	f.ensure()
	for _, c := range f.candidates {
		if containsString(c.SourceKBIDs, kbEntryID) {
			return c, nil
		}
	}
	return skillforge.SkillCandidate{}, skillforge.ErrCandidateNotFound
}

func (f *fakeStore) GetCandidateByHash(_ context.Context, hash string) (skillforge.SkillCandidate, error) {
	f.ensure()
	for _, c := range f.candidates {
		if c.TriggerPhraseHash == hash {
			return c, nil
		}
	}
	return skillforge.SkillCandidate{}, skillforge.ErrCandidateNotFound
}

func (f *fakeStore) GetCandidate(_ context.Context, id string) (skillforge.SkillCandidate, error) {
	f.ensure()
	c, ok := f.candidates[id]
	if !ok {
		return skillforge.SkillCandidate{}, skillforge.ErrCandidateNotFound
	}
	return c, nil
}

func (f *fakeStore) ListCandidates(_ context.Context, status skillforge.CandidateStatus) ([]skillforge.SkillCandidate, error) {
	f.ensure()
	out := make([]skillforge.SkillCandidate, 0, len(f.candidates))
	for _, c := range f.candidates {
		if status == "" || c.Status == status {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeStore) SaveCandidate(_ context.Context, c skillforge.SkillCandidate) error {
	f.ensure()
	existing, ok := f.candidates[c.ID]
	if !ok {
		return skillforge.ErrCandidateNotFound
	}
	existing.Status = c.Status
	existing.PromotedPath = c.PromotedPath
	existing.UpdatedAt = c.UpdatedAt
	f.candidates[c.ID] = existing
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────────

func mustEntry(id, problem, solution string) kb.KBEntry {
	return kb.KBEntry{ID: id, WorkspaceID: "ws1", Problem: problem, Solution: solution, Status: kb.KBPublished}
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func containsAll(list []string, targets []string) bool {
	for _, target := range targets {
		if !containsString(list, target) {
			return false
		}
	}
	return true
}

// ── tests ───────────────────────────────────────────────────────────────────────

// TestDetect_FirstPublish_NoHits_NoCandidate covers the card's 1st acceptance
// scenario: the very first publish has no similar prior entries (empty RAG
// index yet), so the embedding search returns no hits and no candidate is
// created — the LLM is never even called.
func TestDetect_FirstPublish_NoHits_NoCandidate(t *testing.T) {
	search := &fakeSearcher{hits: nil}
	reader := &fakeReader{entries: map[string]kb.KBEntry{}}
	llm := &fakeLLM{}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	entry := mustEntry("kb-1", "deploy fails with gcloud auth error", "run gcloud auth login")
	if err := svc.Detect(context.Background(), entry); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}
	if len(store.candidates) != 0 {
		t.Fatalf("got %d candidates, want 0 on first publish (no similar entries yet)", len(store.candidates))
	}
	if llm.calls != 0 {
		t.Fatalf("got %d llm calls, want 0 when there are no embedding hits", llm.calls)
	}
}

// TestDetect_SecondSimilarPublish_LLMConfirms_CreatesCandidateWithReuseCountTwo
// covers the card's 2nd acceptance scenario: a second, similar publish (B)
// yields an embedding hit against a previously published entry (A), and the
// LLM confirms same_pattern with high confidence. Exactly one SkillCandidate
// is created, anchored on A (TriggerPhrase == A.Problem), already reflecting
// BOTH confirmed occurrences: ReuseCount=2, SourceKBIDs=[A.ID, B.ID].
func TestDetect_SecondSimilarPublish_LLMConfirms_CreatesCandidateWithReuseCountTwo(t *testing.T) {
	a := mustEntry("kb-a", "deploy fails with gcloud auth error", "run gcloud auth login")
	search := &fakeSearcher{hits: []string{"kb-a:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-a": a}}
	llm := &fakeLLM{samePattern: true, confidence: 0.9}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	b := mustEntry("kb-b", "deploy stalls, gcloud auth login required again", "run gcloud auth login")
	if err := svc.Detect(context.Background(), b); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}
	if len(store.candidates) != 1 {
		t.Fatalf("got %d candidates, want exactly 1 confirmed candidate", len(store.candidates))
	}
	var got skillforge.SkillCandidate
	for _, c := range store.candidates {
		got = c
	}
	if got.ReuseCount != 2 {
		t.Fatalf("got reuse_count=%d, want 2 (A and B are both already confirmed occurrences)", got.ReuseCount)
	}
	if got.TriggerPhrase != a.Problem {
		t.Fatalf("got trigger_phrase=%q, want anchored on the OLDER/matched entry %q", got.TriggerPhrase, a.Problem)
	}
	if !containsAll(got.SourceKBIDs, []string{"kb-a", "kb-b"}) {
		t.Fatalf("got source_kb_ids=%v, want to contain kb-a and kb-b", got.SourceKBIDs)
	}
	if got.Status != skillforge.CandidateDraft {
		t.Fatalf("got status=%q, want draft", got.Status)
	}
	if llm.calls != 1 {
		t.Fatalf("got %d llm calls, want exactly 1 (one embedding hit)", llm.calls)
	}
}

// TestDetect_CandidateReady_WritesStagingAndNote_NeverLivePaths covers
// criterion 2 of CD-SKILLFORGE-PROMOTION-MCP: the moment a candidate is
// created (ReuseCount reaches 2), its BodyTemplate is staged at
// .ukar/commands/candidates/<slug>.md and a NoteTypeDiscovery note is emitted
// — but NEITHER live command path (.ukar/commands/global, .claude/commands)
// is ever touched by detection; only an explicit skillforge_candidate-promote
// call (PromotionService.Promote, tested separately) writes those.
func TestDetect_CandidateReady_WritesStagingAndNote_NeverLivePaths(t *testing.T) {
	a := mustEntry("kb-a", "deploy fails with gcloud auth error", "run gcloud auth login")
	search := &fakeSearcher{hits: []string{"kb-a:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-a": a}}
	llm := &fakeLLM{samePattern: true, confidence: 0.9}
	store := &fakeStore{}
	notes := &fakeNoteAdder{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	repoRoot := t.TempDir()
	svc.SetRepoRoot(repoRoot)
	svc.SetNoteAdder(notes)

	b := mustEntry("kb-b", "deploy stalls, gcloud auth login required again", "run gcloud auth login")
	b.SessionID = "sess-1"
	if err := svc.Detect(context.Background(), b); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}

	var candidate skillforge.SkillCandidate
	for _, c := range store.candidates {
		candidate = c
	}
	slug := skillforgeapp.Slugify(candidate.Title)

	stagingPath := filepath.Join(repoRoot, ".ukar", "commands", "candidates", slug+".md")
	stagedContent, err := os.ReadFile(stagingPath)
	if err != nil {
		t.Fatalf("expected staging file at %s, got err: %v", stagingPath, err)
	}
	if string(stagedContent) != candidate.BodyTemplate {
		t.Fatalf("got staged content %q, want candidate.BodyTemplate %q", stagedContent, candidate.BodyTemplate)
	}

	globalPath := filepath.Join(repoRoot, ".ukar", "commands", "global", slug+".md")
	claudePath := filepath.Join(repoRoot, ".claude", "commands", slug+".md")
	if _, err := os.Stat(globalPath); err == nil {
		t.Fatalf("detection must NEVER write the live global path %s", globalPath)
	}
	if _, err := os.Stat(claudePath); err == nil {
		t.Fatalf("detection must NEVER write the live claude path %s", claudePath)
	}

	if len(notes.calls) != 1 {
		t.Fatalf("got %d discovery notes, want exactly 1", len(notes.calls))
	}
	if notes.calls[0].workspaceID != "ws1" || notes.calls[0].sessionID != "sess-1" {
		t.Fatalf("got note workspaceID=%q sessionID=%q, want ws1/sess-1", notes.calls[0].workspaceID, notes.calls[0].sessionID)
	}
	if notes.calls[0].noteType != ctxdomain.NoteTypeDiscovery {
		t.Fatalf("got note type=%q, want NoteTypeDiscovery", notes.calls[0].noteType)
	}
}

// TestDetect_ThirdOccurrence_IncrementsSameCandidate_RegardlessOfWhichMemberMatched
// is the regression test for the reuse_count-never-accumulates bug: once A+B
// have created a candidate, a third confirmed occurrence (C) — whether the
// embedding search happens to match it against A or against B — must
// increment that SAME candidate to reuse_count=3, never create a second one.
func TestDetect_ThirdOccurrence_IncrementsSameCandidate_RegardlessOfWhichMemberMatched(t *testing.T) {
	cases := []struct {
		name  string
		hitID string
	}{
		{"C matches the original entry A", "kb-a"},
		{"C matches the second entry B", "kb-b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := mustEntry("kb-a", "deploy fails with gcloud auth error", "run gcloud auth login")
			b := mustEntry("kb-b", "deploy stalls, gcloud auth login required again", "run gcloud auth login")
			c := mustEntry("kb-c", "deploy stuck again on gcloud auth", "run gcloud auth login")

			search := &fakeSearcher{hits: []string{"kb-a:problem"}}
			reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-a": a, "kb-b": b, "kb-c": c}}
			llm := &fakeLLM{samePattern: true, confidence: 0.9}
			store := &fakeStore{}
			svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
			svc.SetRepoRoot(t.TempDir())

			// Step 1: B confirmed against A -> creates the candidate, reuse_count=2.
			if err := svc.Detect(context.Background(), b); err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(store.candidates) != 1 {
				t.Fatalf("got %d candidates after A+B, want 1", len(store.candidates))
			}
			var createdID string
			for id := range store.candidates {
				createdID = id
			}

			// Step 2: C confirmed against whichever member this case's embedding
			// search happens to hit -> must increment the SAME candidate.
			search.hits = []string{tc.hitID + ":problem"}
			if err := svc.Detect(context.Background(), c); err != nil {
				t.Fatalf("unexpected err: %v", err)
			}

			if len(store.candidates) != 1 {
				t.Fatalf("got %d candidates after A+B+C, want still 1 (no second candidate)", len(store.candidates))
			}
			got, ok := store.candidates[createdID]
			if !ok {
				t.Fatalf("the original candidate id %q no longer exists — a new one was created instead of incrementing", createdID)
			}
			if got.ReuseCount != 3 {
				t.Fatalf("got reuse_count=%d after A+B+C, want 3", got.ReuseCount)
			}
			if !containsAll(got.SourceKBIDs, []string{"kb-a", "kb-b", "kb-c"}) {
				t.Fatalf("got source_kb_ids=%v, want to contain kb-a, kb-b and kb-c", got.SourceKBIDs)
			}
		})
	}
}

// TestDetect_ReprocessingSamePublish_DoesNotDoubleCount covers idempotency:
// re-running detection for a publish already recorded on a candidate (e.g. a
// retry after a downstream failure) must not increment reuse_count again.
func TestDetect_ReprocessingSamePublish_DoesNotDoubleCount(t *testing.T) {
	a := mustEntry("kb-a", "p1", "s1")
	search := &fakeSearcher{hits: []string{"kb-a:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-a": a}}
	llm := &fakeLLM{samePattern: true, confidence: 0.9}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	b := mustEntry("kb-b", "p2", "s2")
	if err := svc.Detect(context.Background(), b); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if err := svc.Detect(context.Background(), b); err != nil { // reprocess the same publish
		t.Fatalf("unexpected err: %v", err)
	}

	if len(store.candidates) != 1 {
		t.Fatalf("got %d candidates, want 1", len(store.candidates))
	}
	for _, c := range store.candidates {
		if c.ReuseCount != 2 {
			t.Fatalf("got reuse_count=%d after reprocessing the same publish, want still 2 (idempotent)", c.ReuseCount)
		}
	}
}

// TestDetect_EmbeddingHitWithoutLLMConfirmation_NoCandidate covers the card's
// 3rd acceptance scenario: an embedding hit alone (cheap first-stage filter)
// must never create a candidate — only an LLM confirmation above the
// confidence threshold does. Covers both an outright "different pattern"
// verdict and a "same pattern" verdict whose confidence falls short.
func TestDetect_EmbeddingHitWithoutLLMConfirmation_NoCandidate(t *testing.T) {
	cases := []struct {
		name        string
		samePattern bool
		confidence  float64
	}{
		{"llm says different pattern", false, 0.95},
		{"llm confident but below threshold", true, 0.79},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prior := mustEntry("kb-1", "unrelated problem", "unrelated solution")
			search := &fakeSearcher{hits: []string{"kb-1:solution"}}
			reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-1": prior}}
			llm := &fakeLLM{samePattern: tc.samePattern, confidence: tc.confidence}
			store := &fakeStore{}
			svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
			svc.SetRepoRoot(t.TempDir())

			entry := mustEntry("kb-2", "a different problem", "a different solution")
			if err := svc.Detect(context.Background(), entry); err != nil {
				t.Fatalf("Detect must never return an error, got %v", err)
			}
			if len(store.candidates) != 0 {
				t.Fatalf("got %d candidates, want 0 (embedding hit alone must not create a candidate)", len(store.candidates))
			}
		})
	}
}

// TestDetect_SearchError_Swallowed covers resilience: a transient embedding
// search failure must be logged and swallowed, never propagated.
func TestDetect_SearchError_Swallowed(t *testing.T) {
	search := &fakeSearcher{err: fmt.Errorf("boom")}
	svc := skillforgeapp.NewCandidateDetectionService(search, &fakeReader{entries: map[string]kb.KBEntry{}}, &fakeLLM{}, &fakeStore{}, nil)
	svc.SetRepoRoot(t.TempDir())
	if err := svc.Detect(context.Background(), mustEntry("kb-1", "p", "s")); err != nil {
		t.Fatalf("Detect must swallow search errors, got %v", err)
	}
}

// TestDetect_LLMError_Swallowed covers resilience: a transient LLM judgment
// failure must be logged and swallowed, never propagated, and must not
// create a candidate.
func TestDetect_LLMError_Swallowed(t *testing.T) {
	prior := mustEntry("kb-1", "p1", "s1")
	search := &fakeSearcher{hits: []string{"kb-1:problem"}}
	reader := &fakeReader{entries: map[string]kb.KBEntry{"kb-1": prior}}
	llm := &fakeLLM{err: fmt.Errorf("backend down")}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, reader, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	if err := svc.Detect(context.Background(), mustEntry("kb-2", "p2", "s2")); err != nil {
		t.Fatalf("Detect must swallow llm errors, got %v", err)
	}
	if len(store.candidates) != 0 {
		t.Fatalf("got %d candidates, want 0 when llm judgment errors", len(store.candidates))
	}
}

// TestDetect_SelfMatchGuard_Skipped covers the defensive self-match guard: if
// a hit resolves back to the entry's own ID it must be skipped before
// hydration or LLM judgment, never producing a candidate.
func TestDetect_SelfMatchGuard_Skipped(t *testing.T) {
	search := &fakeSearcher{hits: []string{"kb-1:problem"}}
	llm := &fakeLLM{samePattern: true, confidence: 0.99}
	store := &fakeStore{}
	svc := skillforgeapp.NewCandidateDetectionService(search, &fakeReader{entries: map[string]kb.KBEntry{}}, llm, store, nil)
	svc.SetRepoRoot(t.TempDir())

	entry := mustEntry("kb-1", "p", "s")
	if err := svc.Detect(context.Background(), entry); err != nil {
		t.Fatalf("Detect must never return an error, got %v", err)
	}
	if len(store.candidates) != 0 || llm.calls != 0 {
		t.Fatalf("self-match must be skipped before hydrate/judge, got candidates=%d llm_calls=%d", len(store.candidates), llm.calls)
	}
}

// CD-SKILLFORGE-DETECTION-TAG-SCOPE tag-scoping tests live in
// candidate_detection_service_adhoc_test.go (split out to stay under the
// 550 LOC/file limit).
