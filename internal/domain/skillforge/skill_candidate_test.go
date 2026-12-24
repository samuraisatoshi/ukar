package skillforge_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

func TestNewSkillCandidate_ValidatesRequiredFields(t *testing.T) {
	cases := []struct {
		name          string
		title         string
		bodyTemplate  string
		triggerPhrase string
		wantErr       error
	}{
		{"empty title", "", "body", "trigger", skillforge.ErrEmptyTitle},
		{"empty body template", "title", "", "trigger", skillforge.ErrEmptyBodyTemplate},
		{"empty trigger phrase", "title", "body", "", skillforge.ErrEmptyTriggerPhrase},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := skillforge.NewSkillCandidate(tc.title, tc.bodyTemplate, tc.triggerPhrase, 2, nil, nil)
			if err != tc.wantErr {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestNewSkillCandidate_DefaultsAndHash(t *testing.T) {
	c, err := skillforge.NewSkillCandidate("Fix flaky test", "do X then Y", "  Deploy STALL on gcloud auth  ", 2, nil, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if c.Status != skillforge.CandidateDraft {
		t.Fatalf("got status=%q, want draft", c.Status)
	}
	if c.ReuseCount != 2 {
		t.Fatalf("got reuse_count=%d, want 2", c.ReuseCount)
	}
	if c.SourceKBIDs == nil || c.SourceCardIDs == nil {
		t.Fatal("nil slices should default to empty, not nil")
	}
	if c.ID == "" {
		t.Fatal("expected a generated ID")
	}
	wantHash := skillforge.TriggerPhraseHash("Deploy stall on gcloud auth")
	if c.TriggerPhraseHash != wantHash {
		t.Fatalf("got hash=%q, want %q (case/whitespace should be normalized)", c.TriggerPhraseHash, wantHash)
	}
}

func TestNewSkillCandidate_ClampsReuseCountBelowOne(t *testing.T) {
	c, err := skillforge.NewSkillCandidate("title", "body", "trigger", 0, nil, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if c.ReuseCount != 1 {
		t.Fatalf("got reuse_count=%d, want clamped to 1", c.ReuseCount)
	}
}

func TestSkillCandidate_PromoteAndReject(t *testing.T) {
	c, err := skillforge.NewSkillCandidate("title", "body", "trigger", 2, nil, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	if err := c.Promote("skills/fix-flaky-test.md"); err != nil {
		t.Fatalf("unexpected err promoting draft: %v", err)
	}
	if c.Status != skillforge.CandidatePromoted || c.PromotedPath != "skills/fix-flaky-test.md" {
		t.Fatalf("got status=%q path=%q after promote", c.Status, c.PromotedPath)
	}
	if err := c.Promote("again"); err != skillforge.ErrInvalidTransition {
		t.Fatalf("got err=%v, want ErrInvalidTransition on double-promote", err)
	}

	rejectMe, _ := skillforge.NewSkillCandidate("title", "body", "trigger2", 2, nil, nil)
	if err := rejectMe.Reject(); err != nil {
		t.Fatalf("unexpected err rejecting draft: %v", err)
	}
	if rejectMe.Status != skillforge.CandidateRejected {
		t.Fatalf("got status=%q, want rejected", rejectMe.Status)
	}
	if err := rejectMe.Reject(); err != skillforge.ErrInvalidTransition {
		t.Fatalf("got err=%v, want ErrInvalidTransition on double-reject", err)
	}
}
