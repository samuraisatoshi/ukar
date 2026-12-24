//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-740 (EP-074): kb_sprints PK composto (id, workspace_id). I2 coexistencia,
// I4 sem upsert cross-ws, I5 reversibilidade guardada. FK kb_cards.sprint_id dropada.

func cpkSprint(id, name string) kanban.Sprint {
	s, err := kanban.NewSprint(id, name, "goal", 5, cpkTS)
	if err != nil {
		panic(err)
	}
	return s
}

// TestSprintCompositePK_Coexistence: o mesmo SP-100 coexiste em 2 workspaces; GetSprint
// escopado retorna o certo; upsert em A nao toca B.
func TestSprintCompositePK_Coexistence(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-spk-a", "ws-spk-b"
	repoA := postgres.NewPgSprintRepo(pool, wsA)
	repoB := postgres.NewPgSprintRepo(pool, wsB)

	if err := repoA.SaveSprint(ctx, cpkSprint("SP-100", "Sprint A")); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := repoB.SaveSprint(ctx, cpkSprint("SP-100", "Sprint B")); err != nil {
		t.Fatalf("save B: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM kb_sprints WHERE id=$1`, "SP-100").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("I2: expected 2 SP-100 rows across workspaces, got %d", n)
	}

	gotA, err := repoA.GetSprint(ctx, "SP-100")
	if err != nil {
		t.Fatalf("get A: %v", err)
	}
	gotB, err := repoB.GetSprint(ctx, "SP-100")
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if gotA.Name != "Sprint A" || gotB.Name != "Sprint B" {
		t.Fatalf("I3: scoped reads wrong: A=%q B=%q", gotA.Name, gotB.Name)
	}

	// I4: upsert A nao toca B.
	if err := repoA.SaveSprint(ctx, cpkSprint("SP-100", "Sprint A v2")); err != nil {
		t.Fatalf("resave A: %v", err)
	}
	gotB2, _ := repoB.GetSprint(ctx, "SP-100")
	if gotB2.Name != "Sprint B" {
		t.Fatalf("I4 violated: B name became %q after A upsert", gotB2.Name)
	}
}

// TestSprintCompositePK_DownUpIdempotent: sem dup cross-ws o down 0066 passa e o
// re-up restaura o PK composto com o sprint intacto (I1).
func TestSprintCompositePK_DownUpIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	const ws = "ws-spk-idem"
	repo := postgres.NewPgSprintRepo(pool, ws)
	if err := repo.SaveSprint(ctx, cpkSprint("SP-300", "Idem")); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 65); err != nil {
		t.Fatalf("down to 65: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 66); err != nil {
		t.Fatalf("up to 66: %v", err)
	}
	// The repository below reads today's columns, so it needs today's schema.
	finishDownUpRoundTrip(t, dsn)
	got, err := repo.GetSprint(ctx, "SP-300")
	if err != nil {
		t.Fatalf("get after down/up: %v", err)
	}
	if got.Name != "Idem" {
		t.Fatalf("I1: sprint lost across down/up: name=%q", got.Name)
	}
}

// TestSprintCompositePK_DownBlockedOnCrossWorkspaceDuplicate: id em >1 workspace -> down aborta (I5).
func TestSprintCompositePK_DownBlockedOnCrossWorkspaceDuplicate(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	a := postgres.NewPgSprintRepo(pool, "ws-spk-dup-a")
	b := postgres.NewPgSprintRepo(pool, "ws-spk-dup-b")
	if err := a.SaveSprint(ctx, cpkSprint("SP-400", "A")); err != nil {
		t.Fatalf("save a: %v", err)
	}
	if err := b.SaveSprint(ctx, cpkSprint("SP-400", "B")); err != nil {
		t.Fatalf("save b: %v", err)
	}
	err := postgres.RunMigrationsToVersion(dsn, 65)
	if err == nil {
		t.Fatalf("I5: expected down 0066 to be blocked by cross-workspace guard")
	}
	if !strings.Contains(err.Error(), "multiple workspaces") {
		t.Fatalf("I5: expected cross-workspace guard error, got %v", err)
	}
}
