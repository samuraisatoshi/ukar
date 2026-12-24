//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const kbWorkspace = "ws-kanban-test"

// kbBoot spins up a pgvector:pg17 container, migrates, and returns a pool.
// Skips cleanly when no container runtime is available.
func kbBoot(t *testing.T) *pgxpool.Pool {
	t.Helper()
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg17",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func kbTestCard(id string) kanban.Card {
	c, err := kanban.NewCard(id, kbWorkspace, "Title "+id, "[[scope-"+id+"]]", kanban.PriorityHigh,
		time.Unix(1700000000, 0).UTC(), []kanban.Criterion{
			{Description: "build passes"},
			{Description: "tests pass"},
		})
	if err != nil {
		panic(err)
	}
	c.ScopeDoc = "12-Scope-Docs/" + id + ".md"
	return c
}

func TestPgCardRepoCRUDAndMove(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgCardRepo(pool, kbWorkspace)

	c := kbTestCard("CD-T1")
	if err := repo.SaveCard(ctx, c); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := repo.GetCard(ctx, "CD-T1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != c.Title || got.Status != kanban.StatusBacklog || got.Priority != kanban.PriorityHigh {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if got.Origin != kanban.OriginPlanned {
		t.Errorf("Origin round-trip = %q, want %q (CD-SPRINT-VALUE-BINDING)", got.Origin, kanban.OriginPlanned)
	}
	if len(got.Criteria) != 2 || got.Criteria[0].Description != "build passes" {
		t.Errorf("criteria not round-tripped: %+v", got.Criteria)
	}

	// Move backlog -> grooming.
	if err := repo.MoveCard(ctx, "CD-T1", kanban.StatusGrooming); err != nil {
		t.Fatalf("move: %v", err)
	}
	got, _ = repo.GetCard(ctx, "CD-T1")
	if got.Status != kanban.StatusGrooming {
		t.Errorf("expected grooming, got %s", got.Status)
	}

	// Git state.
	if err := repo.SetGitState(ctx, "CD-T1", kanban.GitPhaseBranched, "feature/x"); err != nil {
		t.Fatalf("set git state: %v", err)
	}
	got, _ = repo.GetCard(ctx, "CD-T1")
	if got.GitPhase != kanban.GitPhaseBranched || got.Branch != "feature/x" {
		t.Errorf("git state not persisted: %+v", got)
	}

	// MeetCriterion.
	if err := repo.MeetCriterion(ctx, "CD-T1", 0); err != nil {
		t.Fatalf("meet criterion: %v", err)
	}
	got, _ = repo.GetCard(ctx, "CD-T1")
	if !got.Criteria[0].Met || got.Criteria[1].Met {
		t.Errorf("meet criterion wrong state: %+v", got.Criteria)
	}

	// AddCriterion appends at next position.
	if err := repo.AddCriterion(ctx, "CD-T1", "lint clean"); err != nil {
		t.Fatalf("add criterion: %v", err)
	}
	got, _ = repo.GetCard(ctx, "CD-T1")
	if len(got.Criteria) != 3 || got.Criteria[2].Description != "lint clean" {
		t.Errorf("add criterion failed: %+v", got.Criteria)
	}

	// Delete.
	if err := repo.DeleteCard(ctx, "CD-T1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.GetCard(ctx, "CD-T1"); !errors.Is(err, kanban.ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestPgCardRepoWIPCountAndLinks(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgCardRepo(pool, kbWorkspace)

	// Three cards in doing -> WIP count == 3.
	for _, id := range []string{"CD-A", "CD-B", "CD-C"} {
		c := kbTestCard(id)
		c.Status = kanban.StatusDoing
		if err := repo.SaveCard(ctx, c); err != nil {
			t.Fatalf("save %s: %v", id, err)
		}
	}
	n, err := repo.CountByStatus(ctx, kanban.StatusDoing)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 3 {
		t.Errorf("expected WIP 3, got %d", n)
	}

	doing, err := repo.ByStatus(ctx, kanban.StatusDoing)
	if err != nil || len(doing) != 3 {
		t.Fatalf("ByStatus doing: n=%d err=%v", len(doing), err)
	}

	// Links: CD-A depends on CD-B, blocks CD-C.
	if err := repo.AddDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("add dep: %v", err)
	}
	if err := repo.AddBlock(ctx, "CD-A", "CD-C"); err != nil {
		t.Fatalf("add block: %v", err)
	}
	// Idempotent re-add.
	if err := repo.AddDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("re-add dep: %v", err)
	}
	got, _ := repo.GetCard(ctx, "CD-A")
	if len(got.DependsOn) != 1 || got.DependsOn[0] != "CD-B" {
		t.Errorf("depends_on wrong: %+v", got.DependsOn)
	}
	if len(got.Blocks) != 1 || got.Blocks[0] != "CD-C" {
		t.Errorf("blocks wrong: %+v", got.Blocks)
	}

	// Remove dependency.
	if err := repo.RemoveDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("remove dep: %v", err)
	}
	got, _ = repo.GetCard(ctx, "CD-A")
	if len(got.DependsOn) != 0 {
		t.Errorf("expected no deps after remove, got %+v", got.DependsOn)
	}

	// ListCards excludes done unless requested.
	done := kbTestCard("CD-DONE")
	done.Status = kanban.StatusDone
	_ = repo.SaveCard(ctx, done)
	open, _ := repo.ListCards(ctx, kanban.CardFilter{})
	for _, c := range open {
		if c.ID == "CD-DONE" {
			t.Error("ListCards must exclude done by default")
		}
	}
	all, _ := repo.ListCards(ctx, kanban.CardFilter{IncludeDone: true})
	if len(all) != len(open)+1 {
		t.Errorf("IncludeDone should add the done card: open=%d all=%d", len(open), len(all))
	}
}
