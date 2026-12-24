package skillforgeapp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	skillforgeapp "github.com/samuraisatoshi/ukar/internal/app/skillforge"
	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

// mustCandidate builds a ready-to-promote SkillCandidate (ReuseCount=2,
// status=draft) and seeds it directly into store's map — bypassing Detect
// entirely, since these tests exercise PromotionService in isolation.
func mustCandidate(t *testing.T, store *fakeStore, title, body string, reuseCount int, status skillforge.CandidateStatus) skillforge.SkillCandidate {
	t.Helper()
	c, err := skillforge.NewSkillCandidate(title, body, title+" trigger", 2, []string{"kb-a", "kb-b"}, nil)
	if err != nil {
		t.Fatalf("unexpected err building fixture candidate: %v", err)
	}
	c.ReuseCount = reuseCount
	c.Status = status
	store.ensure()
	store.candidates[c.ID] = c
	return c
}

func newPromotionService(t *testing.T, store *fakeStore) (*skillforgeapp.PromotionService, string) {
	t.Helper()
	repoRoot := t.TempDir()
	svc := skillforgeapp.NewPromotionService(store)
	svc.SetRepoRoot(repoRoot)
	return svc, repoRoot
}

// ── adversarial scenario 1: no by_human ──────────────────────────────────────

// TestPromote_WithoutByHuman_AlwaysFails covers CD-SKILLFORGE-PROMOTION-MCP's
// mandatory test 1: no code path promotes automatically. Even a candidate
// that is fully ready (ReuseCount>=2, Status==Draft) must be rejected when
// byHuman is false — the check happens BEFORE any Store read or file write.
func TestPromote_WithoutByHuman_AlwaysFails(t *testing.T) {
	store := &fakeStore{}
	svc, repoRoot := newPromotionService(t, store)
	candidate := mustCandidate(t, store, "Fix flaky test", "# steps\n1. do X\n", 2, skillforge.CandidateDraft)

	_, err := svc.Promote(context.Background(), candidate.ID, false)
	if !errors.Is(err, skillforgeapp.ErrPromotionRequiresHumanConfirmation) {
		t.Fatalf("got err=%v, want ErrPromotionRequiresHumanConfirmation", err)
	}

	// No live-path file must exist — confirmation happens strictly before any write.
	slug := skillforgeapp.Slugify(candidate.Title)
	assertNoLiveFiles(t, repoRoot, slug)

	stored, _ := store.GetCandidate(context.Background(), candidate.ID)
	if stored.Status != skillforge.CandidateDraft {
		t.Fatalf("got status=%q, want still draft (no mutation on a rejected promote)", stored.Status)
	}
}

// ── adversarial scenario 2: ReuseCount<2 even with fabricated staging ───────

// TestPromote_ReuseCountBelowTwo_FailsEvenWithFabricatedStagingArtifacts
// covers CD-SKILLFORGE-PROMOTION-MCP's mandatory test 2: Promote always
// re-reads the candidate from Store (source of truth) and rejects it when
// ReuseCount<2, REGARDLESS of what staging file or note a human (or an
// agent) may have fabricated by hand outside the detection flow.
func TestPromote_ReuseCountBelowTwo_FailsEvenWithFabricatedStagingArtifacts(t *testing.T) {
	store := &fakeStore{}
	svc, repoRoot := newPromotionService(t, store)
	candidate := mustCandidate(t, store, "Too new", "# steps\n", 1, skillforge.CandidateDraft) // ReuseCount=1: not ready

	// Fabricate a staging file by hand, as if a human tried to bypass the Store
	// check by pre-seeding what detection would have written.
	slug := skillforgeapp.Slugify(candidate.Title)
	stagingPath := filepath.Join(repoRoot, ".ukar", "commands", "candidates", slug+".md")
	if err := os.MkdirAll(filepath.Dir(stagingPath), 0o755); err != nil {
		t.Fatalf("setup: mkdir: %v", err)
	}
	if err := os.WriteFile(stagingPath, []byte(candidate.BodyTemplate), 0o644); err != nil {
		t.Fatalf("setup: write staging: %v", err)
	}

	_, err := svc.Promote(context.Background(), candidate.ID, true)
	if !errors.Is(err, skillforge.ErrCandidateNotReady) {
		t.Fatalf("got err=%v, want ErrCandidateNotReady", err)
	}
	assertNoLiveFiles(t, repoRoot, slug)
}

// ── adversarial scenario 3: slug collision on a live path ──────────────────

// TestPromote_SlugCollisionOnLivePath_FailsWithoutOverwriting covers
// CD-SKILLFORGE-PROMOTION-MCP's mandatory test 3: if EITHER live path already
// has a file at the derived slug, Promote fails explicitly and never
// overwrites — checked for both .ukar/commands/global and .claude/commands
// independently.
func TestPromote_SlugCollisionOnLivePath_FailsWithoutOverwriting(t *testing.T) {
	cases := []struct {
		name       string
		liveSubdir []string
	}{
		{"collision on .ukar/commands/global", []string{".ukar", "commands", "global"}},
		{"collision on .claude/commands", []string{".claude", "commands"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			svc, repoRoot := newPromotionService(t, store)
			candidate := mustCandidate(t, store, "Fix flaky test", "# steps\n", 2, skillforge.CandidateDraft)
			slug := skillforgeapp.Slugify(candidate.Title)

			preexistingContent := "# a human already promoted something else here\n"
			livePath := filepath.Join(append([]string{repoRoot}, tc.liveSubdir...)...)
			livePath = filepath.Join(livePath, slug+".md")
			if err := os.MkdirAll(filepath.Dir(livePath), 0o755); err != nil {
				t.Fatalf("setup: mkdir: %v", err)
			}
			if err := os.WriteFile(livePath, []byte(preexistingContent), 0o644); err != nil {
				t.Fatalf("setup: write preexisting: %v", err)
			}

			_, err := svc.Promote(context.Background(), candidate.ID, true)
			if !errors.Is(err, skillforgeapp.ErrCommandAlreadyExists) {
				t.Fatalf("got err=%v, want ErrCommandAlreadyExists", err)
			}

			got, readErr := os.ReadFile(livePath)
			if readErr != nil {
				t.Fatalf("preexisting live file vanished: %v", readErr)
			}
			if string(got) != preexistingContent {
				t.Fatalf("live file was overwritten: got %q, want unchanged %q", got, preexistingContent)
			}

			stored, _ := store.GetCandidate(context.Background(), candidate.ID)
			if stored.Status != skillforge.CandidateDraft {
				t.Fatalf("got status=%q, want still draft (promotion must not partially apply)", stored.Status)
			}
		})
	}
}

// ── adversarial scenario 4: double promotion (idempotency) ──────────────────

// TestPromote_AlreadyPromoted_SecondCallRejected covers CD-SKILLFORGE-PROMOTION-MCP's
// mandatory test 4: promoting an already-Promoted candidate a second time is
// rejected via the Status==Draft precondition — no separate idempotency check
// needed, and the live files from the first promotion are left untouched.
func TestPromote_AlreadyPromoted_SecondCallRejected(t *testing.T) {
	store := &fakeStore{}
	svc, repoRoot := newPromotionService(t, store)
	candidate := mustCandidate(t, store, "Fix flaky test", "# steps\n1. do X\n", 2, skillforge.CandidateDraft)

	first, err := svc.Promote(context.Background(), candidate.ID, true)
	if err != nil {
		t.Fatalf("unexpected err on first promote: %v", err)
	}
	if first.Status != skillforge.CandidatePromoted {
		t.Fatalf("got status=%q after first promote, want promoted", first.Status)
	}

	slug := skillforgeapp.Slugify(candidate.Title)
	globalPath := filepath.Join(repoRoot, ".ukar", "commands", "global", slug+".md")
	before, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatalf("expected live file after first promote: %v", err)
	}

	_, err = svc.Promote(context.Background(), candidate.ID, true)
	if !errors.Is(err, skillforge.ErrCandidateNotReady) {
		t.Fatalf("got err=%v on second promote, want ErrCandidateNotReady (Status!=Draft)", err)
	}

	after, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatalf("live file vanished after second promote attempt: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("live file content changed after rejected second promote")
	}
}

// ── happy path ────────────────────────────────────────────────────────────

// TestPromote_HappyPath_WritesBothLivePathsAndTransitionsStatus is the
// positive control: a ready candidate, promoted by a human, writes the SAME
// BodyTemplate content to both live paths and persists Status=Promoted +
// PromotedPath via SaveCandidate.
func TestPromote_HappyPath_WritesBothLivePathsAndTransitionsStatus(t *testing.T) {
	store := &fakeStore{}
	svc, repoRoot := newPromotionService(t, store)
	candidate := mustCandidate(t, store, "Fix flaky test", "# steps\n1. do X\n2. do Y\n", 2, skillforge.CandidateDraft)

	promoted, err := svc.Promote(context.Background(), candidate.ID, true)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if promoted.Status != skillforge.CandidatePromoted {
		t.Fatalf("got status=%q, want promoted", promoted.Status)
	}
	if promoted.PromotedPath == "" {
		t.Fatal("expected PromotedPath to be set")
	}

	slug := skillforgeapp.Slugify(candidate.Title)
	globalPath := filepath.Join(repoRoot, ".ukar", "commands", "global", slug+".md")
	claudePath := filepath.Join(repoRoot, ".claude", "commands", slug+".md")

	globalContent, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatalf("expected global command file: %v", err)
	}
	claudeContent, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatalf("expected claude command file: %v", err)
	}
	if string(globalContent) != candidate.BodyTemplate || string(claudeContent) != candidate.BodyTemplate {
		t.Fatalf("got global=%q claude=%q, want both == BodyTemplate %q", globalContent, claudeContent, candidate.BodyTemplate)
	}

	stored, err := store.GetCandidate(context.Background(), candidate.ID)
	if err != nil {
		t.Fatalf("unexpected err reading back: %v", err)
	}
	if stored.Status != skillforge.CandidatePromoted {
		t.Fatalf("got persisted status=%q, want promoted (SaveCandidate must have run)", stored.Status)
	}
}

// ── Reject ────────────────────────────────────────────────────────────────

func TestReject_DraftCandidate_TransitionsToRejected(t *testing.T) {
	store := &fakeStore{}
	svc, _ := newPromotionService(t, store)
	candidate := mustCandidate(t, store, "Not useful", "# steps\n", 2, skillforge.CandidateDraft)

	rejected, err := svc.Reject(context.Background(), candidate.ID)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if rejected.Status != skillforge.CandidateRejected {
		t.Fatalf("got status=%q, want rejected", rejected.Status)
	}

	stored, _ := store.GetCandidate(context.Background(), candidate.ID)
	if stored.Status != skillforge.CandidateRejected {
		t.Fatalf("got persisted status=%q, want rejected", stored.Status)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────

// assertNoLiveFiles fails the test if either live command path has a file
// for slug — used by the adversarial tests to prove a rejected Promote never
// wrote anything.
func assertNoLiveFiles(t *testing.T, repoRoot, slug string) {
	t.Helper()
	globalPath := filepath.Join(repoRoot, ".ukar", "commands", "global", slug+".md")
	claudePath := filepath.Join(repoRoot, ".claude", "commands", slug+".md")
	if _, err := os.Stat(globalPath); err == nil {
		t.Fatalf("rejected promote must never write the live global path %s", globalPath)
	}
	if _, err := os.Stat(claudePath); err == nil {
		t.Fatalf("rejected promote must never write the live claude path %s", claudePath)
	}
}
