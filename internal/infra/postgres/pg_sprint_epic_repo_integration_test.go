//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func TestPgSprintRepoLifecycle(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgSprintRepo(pool, kbWorkspace)

	s, err := kanban.NewSprint("SP-T1", "Sprint T1", "goal", 12, time.Unix(1700000000, 0).UTC())
	if err != nil {
		t.Fatalf("new sprint: %v", err)
	}
	if err := repo.SaveSprint(ctx, s); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := repo.GetSprint(ctx, "SP-T1")
	if err != nil || got.Status != kanban.SprintPlanning || got.VelocityPlanned != 12 {
		t.Fatalf("get planning mismatch: %+v err=%v", got, err)
	}

	// Transition: planning -> active -> closed with velocity_actual.
	got.Status = kanban.SprintActive
	got.StartedAt = time.Unix(1700001000, 0).UTC()
	if err := repo.SaveSprint(ctx, got); err != nil {
		t.Fatalf("activate: %v", err)
	}
	got, _ = repo.GetSprint(ctx, "SP-T1")
	if got.Status != kanban.SprintActive || got.StartedAt.IsZero() {
		t.Errorf("active not persisted: %+v", got)
	}

	got.Status = kanban.SprintClosed
	got.VelocityActual = 10
	got.ClosedAt = time.Unix(1700002000, 0).UTC()
	if err := repo.SaveSprint(ctx, got); err != nil {
		t.Fatalf("close: %v", err)
	}
	got, _ = repo.GetSprint(ctx, "SP-T1")
	if got.Status != kanban.SprintClosed || got.VelocityActual != 10 || got.ClosedAt.IsZero() {
		t.Errorf("closed not persisted: %+v", got)
	}

	list, err := repo.ListSprints(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: n=%d err=%v", len(list), err)
	}

	if _, err := repo.GetSprint(ctx, "SP-NOPE"); !errors.Is(err, kanban.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestPgEpicRepoLifecycleAndCount(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgEpicRepo(pool, kbWorkspace)

	e, err := kanban.NewEpic("EP-T1", "Epic T1", "desc", kanban.PriorityHigh, time.Unix(1700000000, 0).UTC())
	if err != nil {
		t.Fatalf("new epic: %v", err)
	}
	if err := repo.SaveEpic(ctx, e); err != nil {
		t.Fatalf("save: %v", err)
	}

	// backlog -> in_progress.
	e.Status = kanban.EpicInProgress
	e.StartedAt = time.Unix(1700001000, 0).UTC()
	if err := repo.SaveEpic(ctx, e); err != nil {
		t.Fatalf("start: %v", err)
	}

	// A second epic, created in backlog first — migration 0027 enforces G-1
	// (single in_progress epic per workspace) as a partial unique index at the
	// schema level (defence-in-depth for the app-layer count-then-save guard),
	// so two epics cannot both be in_progress at once in the same workspace.
	// e must leave in_progress BEFORE e2 enters it.
	e2, _ := kanban.NewEpic("EP-T2", "Epic T2", "desc", kanban.PriorityMedium, time.Unix(1700000000, 0).UTC())
	if err := repo.SaveEpic(ctx, e2); err != nil {
		t.Fatalf("save e2: %v", err)
	}

	// -> pending_approval -> done.
	e.Status = kanban.EpicPendingApproval
	_ = repo.SaveEpic(ctx, e)

	// e2 becomes the sole in_progress epic now that e has moved on — G-1
	// permits this since only one epic holds in_progress at a time.
	e2.Status = kanban.EpicInProgress
	e2.StartedAt = time.Unix(1700001500, 0).UTC()
	if err := repo.SaveEpic(ctx, e2); err != nil {
		t.Fatalf("start e2: %v", err)
	}
	n, err := repo.CountByStatus(ctx, kanban.EpicInProgress)
	if err != nil || n != 1 {
		t.Fatalf("count in_progress: n=%d err=%v", n, err)
	}
	e.Status = kanban.EpicDone
	e.ApprovedAt = time.Unix(1700003000, 0).UTC()
	if err := repo.SaveEpic(ctx, e); err != nil {
		t.Fatalf("approve: %v", err)
	}
	got, _ := repo.GetEpic(ctx, "EP-T1")
	if got.Status != kanban.EpicDone || got.ApprovedAt.IsZero() {
		t.Errorf("done not persisted: %+v", got)
	}

	list, err := repo.ListEpics(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list epics: n=%d err=%v", len(list), err)
	}
}
