package kb_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func validEntry(t *testing.T) kb.KBEntry {
	t.Helper()
	e, err := kb.NewKBEntry(
		"ws-1",
		"The problem statement",
		[]kb.Approach{{Description: "tried X", Reason: "did not scale"}},
		"The solution",
		"context here",
		"rationale here",
		[]string{"go", "postgres"},
	)
	if err != nil {
		t.Fatalf("validEntry: unexpected error: %v", err)
	}
	return e
}

// ── NewKBEntry ────────────────────────────────────────────────────────────────

func TestNewKBEntry_Valid(t *testing.T) {
	e := validEntry(t)

	if e.ID == "" {
		t.Error("expected non-empty ID")
	}
	if e.WorkspaceID != "ws-1" {
		t.Errorf("expected WorkspaceID ws-1, got %q", e.WorkspaceID)
	}
	if e.Status != kb.KBDraft {
		t.Errorf("expected status draft, got %q", e.Status)
	}
	if len(e.FailedApproaches) != 1 {
		t.Errorf("expected 1 approach, got %d", len(e.FailedApproaches))
	}
	if e.CreatedAt.IsZero() {
		t.Error("expected non-zero CreatedAt")
	}
}

func TestNewKBEntry_NilApproachesBecomesEmpty(t *testing.T) {
	e, err := kb.NewKBEntry("ws-1", "p", nil, "s", "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.FailedApproaches == nil {
		t.Error("FailedApproaches should not be nil")
	}
	if e.Tags == nil {
		t.Error("Tags should not be nil")
	}
}

func TestNewKBEntry_ErrProblemTooLong(t *testing.T) {
	longProblem := strings.Repeat("x", 2001)
	_, err := kb.NewKBEntry("ws-1", longProblem, nil, "s", "", "", nil)
	if !errors.Is(err, kb.ErrProblemTooLong) {
		t.Errorf("expected ErrProblemTooLong, got %v", err)
	}
}

func TestNewKBEntry_ErrSolutionTooLong(t *testing.T) {
	longSolution := strings.Repeat("x", 3001)
	_, err := kb.NewKBEntry("ws-1", "problem", nil, longSolution, "", "", nil)
	if !errors.Is(err, kb.ErrSolutionTooLong) {
		t.Errorf("expected ErrSolutionTooLong, got %v", err)
	}
}

// ── Publish FSM ───────────────────────────────────────────────────────────────

func TestPublish_FromDraft_OK(t *testing.T) {
	e := validEntry(t)
	if err := e.Publish(); err != nil {
		t.Fatalf("Publish from draft: unexpected error: %v", err)
	}
	if e.Status != kb.KBPublished {
		t.Errorf("expected status published, got %q", e.Status)
	}
}

func TestPublish_FromPublished_ErrInvalidTransition(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	err := e.Publish()
	if !errors.Is(err, kb.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestPublish_FromDeprecated_ErrInvalidTransition(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	_ = e.Deprecate()
	err := e.Publish()
	if !errors.Is(err, kb.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}

// ── Deprecate FSM ─────────────────────────────────────────────────────────────

func TestDeprecate_FromPublished_OK(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	if err := e.Deprecate(); err != nil {
		t.Fatalf("Deprecate from published: unexpected error: %v", err)
	}
	if e.Status != kb.KBDeprecated {
		t.Errorf("expected status deprecated, got %q", e.Status)
	}
}

func TestDeprecate_FromDraft_ErrInvalidTransition(t *testing.T) {
	e := validEntry(t)
	err := e.Deprecate()
	if !errors.Is(err, kb.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestDeprecate_FromDeprecated_ErrInvalidTransition(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	_ = e.Deprecate()
	err := e.Deprecate()
	if !errors.Is(err, kb.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}

// ── Update ────────────────────────────────────────────────────────────────────

func TestUpdate_DraftAllowed(t *testing.T) {
	e := validEntry(t)
	err := e.Update("new problem", nil, "new solution", "ctx", "rat", []string{"tag1"})
	if err != nil {
		t.Fatalf("Update on draft: unexpected error: %v", err)
	}
	if e.Problem != "new problem" {
		t.Errorf("expected problem updated, got %q", e.Problem)
	}
}

func TestUpdate_PublishedAllowed(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	if err := e.Update("x", nil, "y", "", "", nil); err != nil {
		t.Fatalf("published entry must be editable in place, got %v", err)
	}
	if e.Problem != "x" {
		t.Errorf("expected problem updated on published entry, got %q", e.Problem)
	}
}

func TestUpdate_DeprecatedRejected(t *testing.T) {
	e := validEntry(t)
	_ = e.Publish()
	_ = e.Deprecate()
	if err := e.Update("x", nil, "y", "", "", nil); !errors.Is(err, kb.ErrCannotUpdateDeprecated) {
		t.Errorf("expected ErrCannotUpdateDeprecated on a deprecated entry, got %v", err)
	}
}

func TestUpdate_ErrProblemTooLong(t *testing.T) {
	e := validEntry(t)
	err := e.Update(strings.Repeat("x", 2001), nil, "s", "", "", nil)
	if !errors.Is(err, kb.ErrProblemTooLong) {
		t.Errorf("expected ErrProblemTooLong, got %v", err)
	}
}

func TestUpdate_ErrSolutionTooLong(t *testing.T) {
	e := validEntry(t)
	err := e.Update("p", nil, strings.Repeat("x", 3001), "", "", nil)
	if !errors.Is(err, kb.ErrSolutionTooLong) {
		t.Errorf("expected ErrSolutionTooLong, got %v", err)
	}
}
