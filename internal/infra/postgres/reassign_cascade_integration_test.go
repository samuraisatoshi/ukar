//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-745 (EP-074): regressao do reassign card-level (HTTP 500). As FKs compostas
// das filhas ganham ON UPDATE CASCADE (0069), entao re-stampar workspace_id do
// card propaga atomicamente a criteria/gates/deps em vez de violar a FK.

// rsgRegisterWS registers a workspace row so ReassignTree's target/source
// registration check passes (kb_cards has no FK to workspaces, but reassign validates).
func rsgRegisterWS(t *testing.T, pool *pgxpool.Pool, ctx context.Context, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, err := pool.Exec(ctx,
			`INSERT INTO workspaces (id, name, directory) VALUES ($1,$1,'/tmp/'||$1) ON CONFLICT (id) DO NOTHING`, id); err != nil {
			t.Fatalf("register ws %s: %v", id, err)
		}
	}
}

// TestReassignCardCascade: ReassignTree de um card com criteria+gate cross-workspace
// move o card E as filhas para o target, sem FK error (a regressao corrigida).
func TestReassignCardCascade(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-rsg-a", "ws-rsg-b"
	rsgRegisterWS(t, pool, ctx, wsA, wsB)

	cardRepo := postgres.NewPgCardRepo(pool, wsA)
	if err := cardRepo.SaveCard(ctx, cpkCard("CD-RSG", wsA, "reassign me", kanban.PriorityHigh, "c1", "c2")); err != nil {
		t.Fatalf("save card: %v", err)
	}
	gatesA := postgres.NewPgGateRepo(pool, wsA)
	g, _ := kanban.NewGate("CD-RSG", "review", "build", "", true, nil)
	if err := gatesA.SaveGate(ctx, g); err != nil {
		t.Fatalf("save gate: %v", err)
	}

	// The failing path: ReassignTree re-stamps kb_cards.workspace_id.
	rr := postgres.NewPgReassignRepo(pool)
	res, err := rr.ReassignTree(ctx, wsA, wsB, nil, nil, []string{"CD-RSG"})
	if err != nil {
		t.Fatalf("reassign card cross-workspace: %v", err)
	}
	if res.Cards < 1 {
		t.Fatalf("expected >=1 card reassigned, got %d", res.Cards)
	}

	// Card + children now live in wsB (ON UPDATE CASCADE).
	repoB := postgres.NewPgCardRepo(pool, wsB)
	got, err := repoB.GetCard(ctx, "CD-RSG")
	if err != nil {
		t.Fatalf("get in B: %v", err)
	}
	if len(got.Criteria) != 2 {
		t.Fatalf("criteria not cascaded to B: %d (want 2)", len(got.Criteria))
	}
	gatesB := postgres.NewPgGateRepo(pool, wsB)
	lg, _ := gatesB.ListGates(ctx, "CD-RSG")
	if len(lg) != 1 {
		t.Fatalf("gate not cascaded to B: %d (want 1)", len(lg))
	}

	// Gone from wsA.
	repoA := postgres.NewPgCardRepo(pool, wsA)
	if _, err := repoA.GetCard(ctx, "CD-RSG"); err == nil {
		t.Fatalf("card still present in source workspace A after reassign")
	}
}

// TestReassignCascade_MigrationIdempotent: down 0069 -> up 0069 mantem o reassign
// funcionando (idempotencia da recriacao das FKs).
func TestReassignCascade_MigrationIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 68); err != nil {
		t.Fatalf("down to 68: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 69); err != nil {
		t.Fatalf("up to 69: %v", err)
	}
	// The repositories below read today's columns, so they need today's schema.
	finishDownUpRoundTrip(t, dsn)
	ctx := context.Background()
	const wsA, wsB = "ws-rsg2-a", "ws-rsg2-b"
	rsgRegisterWS(t, pool, ctx, wsA, wsB)
	cardRepo := postgres.NewPgCardRepo(pool, wsA)
	if err := cardRepo.SaveCard(ctx, cpkCard("CD-RSG2", wsA, "x", kanban.PriorityHigh, "c1")); err != nil {
		t.Fatalf("save: %v", err)
	}
	rr := postgres.NewPgReassignRepo(pool)
	if _, err := rr.ReassignTree(ctx, wsA, wsB, nil, nil, []string{"CD-RSG2"}); err != nil {
		t.Fatalf("reassign after down/up: %v", err)
	}
}

// TestReassignMovesCardTasks (CD-746): ReassignTree de um card move tambem os
// card_tasks do card (e os contracts via ON UPDATE CASCADE) para o target.
func TestReassignMovesCardTasks(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-rsgct-a", "ws-rsgct-b"
	rsgRegisterWS(t, pool, ctx, wsA, wsB)

	if err := postgres.NewPgCardRepo(pool, wsA).SaveCard(ctx, cpkCard("CD-RCT", wsA, "x", kanban.PriorityHigh, "c1")); err != nil {
		t.Fatalf("save card: %v", err)
	}
	ctRepoA := cardtaskinfra.NewPgCardTaskRepository(pool, wsA)
	if err := ctRepoA.Save(ctx, cpkTask("CT-RCT-1", "CD-RCT", "summary")); err != nil {
		t.Fatalf("save card_task: %v", err)
	}

	rr := postgres.NewPgReassignRepo(pool)
	if _, err := rr.ReassignTree(ctx, wsA, wsB, nil, nil, []string{"CD-RCT"}); err != nil {
		t.Fatalf("reassign: %v", err)
	}

	if _, err := cardtaskinfra.NewPgCardTaskRepository(pool, wsB).Get(ctx, "CT-RCT-1"); err != nil {
		t.Fatalf("card_task not in target B: %v", err)
	}
	if _, err := ctRepoA.Get(ctx, "CT-RCT-1"); err == nil {
		t.Fatalf("card_task still in source A after reassign")
	}
	var cb int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM card_task_contracts WHERE task_id=$1 AND workspace_id=$2`, "CT-RCT-1", wsB).Scan(&cb)
	if cb != 1 {
		t.Fatalf("contract not cascaded to B: %d (want 1)", cb)
	}
}
