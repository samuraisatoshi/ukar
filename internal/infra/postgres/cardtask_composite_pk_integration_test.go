//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	ctdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-741 (EP-074): card_tasks/card_task_contracts PK composto (id/task_id,
// workspace_id). I2 coexistencia, I3 reads escopados + cascade do contract,
// I4 sem update cross-ws, I5 reversibilidade guardada.

func cpkTask(id, cardID, summary string) ctdomain.CardTask {
	c, err := ctdomain.NewTaskContract(id, cardID, summary,
		ctdomain.Unit{Type: "class", Name: "pkg.Thing"}, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		panic(err)
	}
	t, err := ctdomain.NewCardTask(id, c, cpkTS)
	if err != nil {
		panic(err)
	}
	return t
}

// TestCardTaskCompositePK_Coexistence: mesmo CT-100 coexiste em 2 workspaces;
// Get/ListByCard escopados; update A nao toca B; delete A cascateia so o contract de A.
func TestCardTaskCompositePK_Coexistence(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-ctk-a", "ws-ctk-b"
	repoA := cardtaskinfra.NewPgCardTaskRepository(pool, wsA)
	repoB := cardtaskinfra.NewPgCardTaskRepository(pool, wsB)

	if err := repoA.Save(ctx, cpkTask("CT-100", "CD-X", "Summary A")); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := repoB.Save(ctx, cpkTask("CT-100", "CD-X", "Summary B")); err != nil {
		t.Fatalf("save B: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM card_tasks WHERE id=$1`, "CT-100").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("I2: expected 2 CT-100 rows across workspaces, got %d", n)
	}

	gotA, err := repoA.Get(ctx, "CT-100")
	if err != nil {
		t.Fatalf("get A: %v", err)
	}
	gotB, err := repoB.Get(ctx, "CT-100")
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if gotA.Contract.CardSummary != "Summary A" || gotB.Contract.CardSummary != "Summary B" {
		t.Fatalf("I3: scoped reads wrong: A=%q B=%q", gotA.Contract.CardSummary, gotB.Contract.CardSummary)
	}

	lA, _ := repoA.ListByCard(ctx, "CD-X")
	lB, _ := repoB.ListByCard(ctx, "CD-X")
	if len(lA) != 1 || len(lB) != 1 {
		t.Fatalf("ListByCard cross-talk: A=%d B=%d (want 1/1)", len(lA), len(lB))
	}

	// I4: update A nao toca B.
	ta := gotA
	ta.WorktreePath = "/wt/a"
	if err := repoA.Update(ctx, ta); err != nil {
		t.Fatalf("update A: %v", err)
	}
	gotB2, _ := repoB.Get(ctx, "CT-100")
	if gotB2.WorktreePath != "" {
		t.Fatalf("I4 violated: B worktree became %q after A update", gotB2.WorktreePath)
	}

	// Cascade: delete A's task removes A's contract; B's contract intact.
	if err := repoA.Delete(ctx, "CT-100"); err != nil {
		t.Fatalf("delete A: %v", err)
	}
	var ca, cb int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM card_task_contracts WHERE task_id=$1 AND workspace_id=$2`, "CT-100", wsA).Scan(&ca)
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM card_task_contracts WHERE task_id=$1 AND workspace_id=$2`, "CT-100", wsB).Scan(&cb)
	if ca != 0 {
		t.Fatalf("cascade failed: A contract still present (%d)", ca)
	}
	if cb != 1 {
		t.Fatalf("cross-talk: B contract affected by A delete (%d, want 1)", cb)
	}
}

// TestCardTaskCompositePK_DownUpIdempotent: sem dup cross-ws o down 0068 passa e o
// re-up restaura o PK composto com o task+contract intactos (I1).
func TestCardTaskCompositePK_DownUpIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	const ws = "ws-ctk-idem"
	repo := cardtaskinfra.NewPgCardTaskRepository(pool, ws)
	// Parent card so the re-up backfill re-derives workspace_id from kb_cards
	// (the realistic path; orphan card_tasks fall back to the boot workspace).
	if err := postgres.NewPgCardRepo(pool, ws).SaveCard(ctx, cpkCard("CD-Y", ws, "parent", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save parent card: %v", err)
	}
	if err := repo.Save(ctx, cpkTask("CT-300", "CD-Y", "Idem")); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 67); err != nil {
		t.Fatalf("down to 67: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 68); err != nil {
		t.Fatalf("up to 68: %v", err)
	}
	// The repository below reads today's columns, so it needs today's schema.
	finishDownUpRoundTrip(t, dsn)
	got, err := repo.Get(ctx, "CT-300")
	if err != nil {
		t.Fatalf("get after down/up: %v", err)
	}
	if got.Contract.CardSummary != "Idem" {
		t.Fatalf("I1: cardtask lost across down/up: %q", got.Contract.CardSummary)
	}
}

// TestCardTaskCompositePK_DownBlockedOnCrossWorkspaceDuplicate: id em >1 workspace -> down aborta (I5).
func TestCardTaskCompositePK_DownBlockedOnCrossWorkspaceDuplicate(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	a := cardtaskinfra.NewPgCardTaskRepository(pool, "ws-ctk-dup-a")
	b := cardtaskinfra.NewPgCardTaskRepository(pool, "ws-ctk-dup-b")
	if err := a.Save(ctx, cpkTask("CT-400", "CD-Z", "A")); err != nil {
		t.Fatalf("save a: %v", err)
	}
	if err := b.Save(ctx, cpkTask("CT-400", "CD-Z", "B")); err != nil {
		t.Fatalf("save b: %v", err)
	}
	err := postgres.RunMigrationsToVersion(dsn, 67)
	if err == nil {
		t.Fatalf("I5: expected down 0068 to be blocked by cross-workspace guard")
	}
	if !strings.Contains(err.Error(), "multiple workspaces") {
		t.Fatalf("I5: expected cross-workspace guard error, got %v", err)
	}
}
