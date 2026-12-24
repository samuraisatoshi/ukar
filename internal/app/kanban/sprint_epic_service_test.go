package kbapp

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestSprintServiceLifecycle(t *testing.T) {
	ctx := context.Background()
	sr := newFakeSprintRepo()
	cr := newFakeCardRepo()
	svc := NewSprintService(sr, cr, newClock())

	if _, err := svc.Create(ctx, "SP-1", "Sprint 1", "goal", 12); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Cannot close a planning sprint.
	if err := svc.Close(ctx, "SP-1"); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Errorf("close planning: want ErrInvalidTransition, got %v", err)
	}
	if err := svc.Activate(ctx, "SP-1"); err != nil {
		t.Fatalf("activate: %v", err)
	}
	// Two done cards in the sprint -> velocity_actual = 2.
	for _, id := range []string{"CD-1", "CD-2"} {
		c, _ := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
		c.SprintID, c.Status = "SP-1", kanban.StatusDone
		_ = cr.SaveCard(ctx, c)
	}
	if err := svc.Close(ctx, "SP-1"); err != nil {
		t.Fatalf("close: %v", err)
	}
	got, _ := sr.GetSprint(ctx, "SP-1")
	if got.Status != kanban.SprintClosed || got.VelocityActual != 2 || got.ClosedAt.IsZero() {
		t.Errorf("close result wrong: %+v", got)
	}
}

// TestEpicService_G1_SingleInProgress drives two Starts concurrently through
// the count-then-save window. The repo's save-time invariant (mirroring the
// migration-0027 partial unique index) must let exactly one win, so the G-1
// guarantee holds even when the pre-count races.
func TestEpicService_G1_SingleInProgress(t *testing.T) {
	ctx := context.Background()
	er := newConflictEpicRepo()
	svc := NewEpicService(er, newClock())

	ids := []string{"EP-1", "EP-2"}
	for _, id := range ids {
		e, _ := kanban.NewEpic(id, "t", "d", kanban.PriorityHigh, newClock().Now())
		if err := er.SaveEpic(ctx, e); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}

	var wg sync.WaitGroup
	errs := make([]error, len(ids))
	wg.Add(len(ids))
	for i, id := range ids {
		go func(i int, id string) {
			defer wg.Done()
			errs[i] = svc.Start(ctx, id)
		}(i, id)
	}
	wg.Wait()

	success, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, kanban.ErrEpicInProgress):
			conflicts++
		default:
			t.Fatalf("unexpected error from Start: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Errorf("G-1: want exactly 1 success + 1 conflict, got success=%d conflict=%d", success, conflicts)
	}

	all, _ := er.ListEpics(ctx)
	inProgress := 0
	for _, e := range all {
		if e.Status == kanban.EpicInProgress {
			inProgress++
		}
	}
	if inProgress != 1 {
		t.Errorf("want exactly 1 in_progress epic after the race, got %d", inProgress)
	}
}

func TestEpicServiceG1AndApproval(t *testing.T) {
	ctx := context.Background()
	er := newFakeEpicRepo()
	svc := NewEpicService(er, newClock())

	_, _ = svc.Create(ctx, "EP-1", "Epic 1", "d", kanban.PriorityHigh)
	_, _ = svc.Create(ctx, "EP-2", "Epic 2", "d", kanban.PriorityHigh)

	if err := svc.Start(ctx, "EP-1"); err != nil {
		t.Fatalf("start EP-1: %v", err)
	}
	// G-1: starting a second epic while one is in_progress is rejected.
	if err := svc.Start(ctx, "EP-2"); !errors.Is(err, kanban.ErrEpicInProgress) {
		t.Errorf("G-1: want ErrEpicInProgress, got %v", err)
	}

	// Complete -> pending_approval.
	if err := svc.Complete(ctx, "EP-1"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	got, _ := er.GetEpic(ctx, "EP-1")
	if got.Status != kanban.EpicPendingApproval {
		t.Errorf("want pending_approval, got %s", got.Status)
	}

	// Approve requires a human actor.
	if err := svc.Approve(ctx, "EP-1", false); !errors.Is(err, kanban.ErrApprovalRequired) {
		t.Errorf("non-human approve: want ErrApprovalRequired, got %v", err)
	}
	if err := svc.Approve(ctx, "EP-1", true); err != nil {
		t.Fatalf("human approve: %v", err)
	}
	got, _ = er.GetEpic(ctx, "EP-1")
	if got.Status != kanban.EpicDone || got.ApprovedAt.IsZero() {
		t.Errorf("approve result wrong: %+v", got)
	}

	// Now EP-1 is done, EP-2 may start (no in_progress epic remains).
	if err := svc.Start(ctx, "EP-2"); err != nil {
		t.Errorf("EP-2 should start after EP-1 done: %v", err)
	}
}

// TestEpicServicePauseAndRestart covers CD-KANBAN-EPIC-PAUSE-TOOL: pausing an
// in_progress epic releases G-1 without completing/discarding it, and
// epic-start resumes a paused epic exactly like any other backlog epic.
func TestEpicServicePauseAndRestart(t *testing.T) {
	ctx := context.Background()
	er := newFakeEpicRepo()
	svc := NewEpicService(er, newClock())

	_, _ = svc.Create(ctx, "EP-1", "Epic 1", "d", kanban.PriorityHigh)
	_, _ = svc.Create(ctx, "EP-2", "Epic 2", "d", kanban.PriorityHigh)

	// Pausing a backlog epic (never started) is an invalid transition.
	if err := svc.Pause(ctx, "EP-1"); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Errorf("pause from backlog: want ErrInvalidTransition, got %v", err)
	}

	if err := svc.Start(ctx, "EP-1"); err != nil {
		t.Fatalf("start EP-1: %v", err)
	}
	if err := svc.Pause(ctx, "EP-1"); err != nil {
		t.Fatalf("pause EP-1: %v", err)
	}
	got, _ := er.GetEpic(ctx, "EP-1")
	if got.Status != kanban.EpicBacklog {
		t.Errorf("want backlog after pause, got %s", got.Status)
	}
	if got.Metadata["paused_at"] == "" {
		t.Error("want paused_at recorded in metadata")
	}
	if !got.StartedAt.Equal(newClock().Now()) {
		t.Errorf("StartedAt must survive the pause, got %v", got.StartedAt)
	}

	// Pausing again (now backlog, not in_progress) is rejected.
	if err := svc.Pause(ctx, "EP-1"); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Errorf("pause from backlog again: want ErrInvalidTransition, got %v", err)
	}

	// epic-start resumes a paused epic exactly like a fresh backlog epic,
	// with no special-casing, and G-1 still holds against a second epic.
	if err := svc.Start(ctx, "EP-1"); err != nil {
		t.Fatalf("resume paused EP-1: %v", err)
	}
	if err := svc.Start(ctx, "EP-2"); !errors.Is(err, kanban.ErrEpicInProgress) {
		t.Errorf("G-1 after resume: want ErrEpicInProgress, got %v", err)
	}
}
