//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-739 (EP-074): kb_epics PK composto (id, workspace_id). Mesmas invariantes do
// CD-738 aplicaveis a epics: I2 identidade/coexistencia, I4 sem upsert cross-ws,
// I5 reversibilidade guardada. Sem tabela-filha (a FK kb_cards.epic_id foi dropada).

func cpkEpic(id, title string, prio kanban.Priority) kanban.Epic {
	e, err := kanban.NewEpic(id, title, "", prio, time.Unix(1700000000, 0).UTC())
	if err != nil {
		panic(err)
	}
	return e
}

// TestEpicCompositePK_Coexistence: o mesmo EP-100 coexiste em 2 workspaces; GetEpic
// escopado retorna o certo; upsert em A nao toca B.
func TestEpicCompositePK_Coexistence(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-epk-a", "ws-epk-b"
	repoA := postgres.NewPgEpicRepo(pool, wsA)
	repoB := postgres.NewPgEpicRepo(pool, wsB)

	if err := repoA.SaveEpic(ctx, cpkEpic("EP-100", "Epic A", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := repoB.SaveEpic(ctx, cpkEpic("EP-100", "Epic B", kanban.PriorityLow)); err != nil {
		t.Fatalf("save B: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM kb_epics WHERE id=$1`, "EP-100").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("I2: expected 2 EP-100 rows across workspaces, got %d", n)
	}

	gotA, err := repoA.GetEpic(ctx, "EP-100")
	if err != nil {
		t.Fatalf("get A: %v", err)
	}
	gotB, err := repoB.GetEpic(ctx, "EP-100")
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if gotA.Title != "Epic A" || gotB.Title != "Epic B" {
		t.Fatalf("I3: scoped reads wrong: A=%q B=%q", gotA.Title, gotB.Title)
	}

	// I4: upsert A nao toca B.
	if err := repoA.SaveEpic(ctx, cpkEpic("EP-100", "Epic A v2", kanban.PriorityHigh)); err != nil {
		t.Fatalf("resave A: %v", err)
	}
	gotB2, _ := repoB.GetEpic(ctx, "EP-100")
	if gotB2.Title != "Epic B" {
		t.Fatalf("I4 violated: B title became %q after A upsert", gotB2.Title)
	}
}

// TestEpicCompositePK_DownUpIdempotent: sem dup cross-ws o down 0065 passa (PK volta
// a (id)) e o re-up restaura o PK composto com o epic intacto (I1).
func TestEpicCompositePK_DownUpIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	const ws = "ws-epk-idem"
	repo := postgres.NewPgEpicRepo(pool, ws)
	if err := repo.SaveEpic(ctx, cpkEpic("EP-300", "Idem", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 64); err != nil {
		t.Fatalf("down to 64: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 65); err != nil {
		t.Fatalf("up to 65: %v", err)
	}
	got, err := repo.GetEpic(ctx, "EP-300")
	if err != nil {
		t.Fatalf("get after down/up: %v", err)
	}
	if got.Title != "Idem" {
		t.Fatalf("I1: epic lost across down/up: title=%q", got.Title)
	}
}

// TestEpicCompositePK_DownBlockedOnCrossWorkspaceDuplicate: quando um id existe em
// >1 workspace o down 0065 aborta (I5).
func TestEpicCompositePK_DownBlockedOnCrossWorkspaceDuplicate(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	a := postgres.NewPgEpicRepo(pool, "ws-epk-dup-a")
	b := postgres.NewPgEpicRepo(pool, "ws-epk-dup-b")
	if err := a.SaveEpic(ctx, cpkEpic("EP-400", "A", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save a: %v", err)
	}
	if err := b.SaveEpic(ctx, cpkEpic("EP-400", "B", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save b: %v", err)
	}
	err := postgres.RunMigrationsToVersion(dsn, 64)
	if err == nil {
		t.Fatalf("I5: expected down 0065 to be blocked by cross-workspace guard")
	}
	if !strings.Contains(err.Error(), "multiple workspaces") {
		t.Fatalf("I5: expected cross-workspace guard error, got %v", err)
	}
}
