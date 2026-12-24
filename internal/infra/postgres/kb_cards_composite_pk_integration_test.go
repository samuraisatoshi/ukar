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

// CD-738 (EP-074) composite-PK invariants. kb_cards PK is (id, workspace_id):
//   I1 no data loss, I2 identity (coexistence), I3 referential integrity (no
//   cross-talk + composite child FK), I4 no cross-workspace upsert,
//   I5 reversibility guarded (down aborts when an id spans >1 workspace).

var cpkTS = time.Unix(1700000000, 0).UTC()

func cpkCard(id, ws, title string, prio kanban.Priority, crits ...string) kanban.Card {
	cs := make([]kanban.Criterion, 0, len(crits))
	for _, d := range crits {
		cs = append(cs, kanban.Criterion{Description: d})
	}
	c, err := kanban.NewCard(id, ws, title, "", prio, cpkTS, cs)
	if err != nil {
		panic(err)
	}
	return c
}

// TestCompositePK_Coexistence covers I2/I3/I4: the same CD-100 lives in two
// workspaces with independent content, criteria, gates and links, and an
// upsert in one never bleeds into the other.
func TestCompositePK_Coexistence(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-cpk-a", "ws-cpk-b"
	repoA := postgres.NewPgCardRepo(pool, wsA)
	repoB := postgres.NewPgCardRepo(pool, wsB)
	gatesA := postgres.NewPgGateRepo(pool, wsA)
	gatesB := postgres.NewPgGateRepo(pool, wsB)

	cardA := cpkCard("CD-100", wsA, "Card A", kanban.PriorityHigh, "a-crit-1", "a-crit-2")
	cardB := cpkCard("CD-100", wsB, "Card B", kanban.PriorityLow, "b-crit-1")
	if err := repoA.SaveCard(ctx, cardA); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := repoB.SaveCard(ctx, cardB); err != nil {
		t.Fatalf("save B: %v", err)
	}

	// I2: both rows coexist under the same id.
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM kb_cards WHERE id=$1`, "CD-100").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("I2: expected 2 CD-100 rows across workspaces, got %d", n)
	}

	// I3: scoped GetCard returns the right card with only its own criteria.
	gotA, err := repoA.GetCard(ctx, "CD-100")
	if err != nil {
		t.Fatalf("get A: %v", err)
	}
	if gotA.Title != "Card A" || len(gotA.Criteria) != 2 {
		t.Fatalf("I3 A: title=%q criteria=%d (want Card A/2)", gotA.Title, len(gotA.Criteria))
	}
	gotB, err := repoB.GetCard(ctx, "CD-100")
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if gotB.Title != "Card B" || len(gotB.Criteria) != 1 {
		t.Fatalf("I3 B: title=%q criteria=%d (want Card B/1)", gotB.Title, len(gotB.Criteria))
	}

	// I4: re-upserting A must not touch B.
	cardA.Title = "Card A v2"
	if err := repoA.SaveCard(ctx, cardA); err != nil {
		t.Fatalf("resave A: %v", err)
	}
	gotB2, _ := repoB.GetCard(ctx, "CD-100")
	if gotB2.Title != "Card B" {
		t.Fatalf("I4 violated: B title became %q after A upsert", gotB2.Title)
	}

	// Gates scoped per workspace, no cross-talk.
	gA, _ := kanban.NewGate("CD-100", "grooming", "sdd-tla", "ev-A", true, nil)
	gB, _ := kanban.NewGate("CD-100", "grooming", "ac-completeness", "ev-B", true, nil)
	if err := gatesA.SaveGate(ctx, gA); err != nil {
		t.Fatalf("gate A: %v", err)
	}
	if err := gatesB.SaveGate(ctx, gB); err != nil {
		t.Fatalf("gate B: %v", err)
	}
	lA, _ := gatesA.ListGates(ctx, "CD-100")
	lB, _ := gatesB.ListGates(ctx, "CD-100")
	if len(lA) != 1 || lA[0].Name != "sdd-tla" {
		t.Fatalf("gates A cross-talk: %+v", lA)
	}
	if len(lB) != 1 || lB[0].Name != "ac-completeness" {
		t.Fatalf("gates B cross-talk: %+v", lB)
	}

	// Dependencies scoped: a link in A is invisible to B.
	if err := repoA.AddDependency(ctx, "CD-100", "CD-1"); err != nil {
		t.Fatalf("dep A: %v", err)
	}
	gotA2, _ := repoA.GetCard(ctx, "CD-100")
	gotB3, _ := repoB.GetCard(ctx, "CD-100")
	if len(gotA2.DependsOn) != 1 {
		t.Fatalf("A deps = %d, want 1", len(gotA2.DependsOn))
	}
	if len(gotB3.DependsOn) != 0 {
		t.Fatalf("dep cross-talk: B deps = %d, want 0", len(gotB3.DependsOn))
	}
}

// TestCompositePK_ChildFKRejectsWrongWorkspace covers I3: the composite child FK
// rejects a criterion whose (card_id, workspace_id) has no parent card.
func TestCompositePK_ChildFKRejectsWrongWorkspace(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const ws = "ws-cpk-fk"
	repo := postgres.NewPgCardRepo(pool, ws)
	if err := repo.SaveCard(ctx, cpkCard("CD-200", ws, "Card", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save: %v", err)
	}
	_, err := pool.Exec(ctx,
		`INSERT INTO kb_criteria (card_id, workspace_id, position, description, met) VALUES ($1,$2,0,'x',false)`,
		"CD-200", "ws-cpk-fk-NONEXISTENT")
	if !isFKViolation(err) {
		t.Fatalf("expected composite FK violation (23503), got %v", err)
	}
}

// TestCompositePK_DownUpIdempotent covers I1/I5 happy path: with no cross-workspace
// duplicate the 0064 down succeeds (workspace_id dropped), and re-applying up
// restores the composite schema with the card data intact.
func TestCompositePK_DownUpIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	const ws = "ws-cpk-idem"
	repo := postgres.NewPgCardRepo(pool, ws)
	if err := repo.SaveCard(ctx, cpkCard("CD-300", ws, "Idem", kanban.PriorityHigh, "c1")); err != nil {
		t.Fatalf("save: %v", err)
	}

	// Down 0064 (-> v63): no cross-ws dup, so the I5 guard passes and the column
	// is dropped.
	if err := postgres.RunMigrationsToVersion(dsn, 63); err != nil {
		t.Fatalf("down to 63: %v", err)
	}
	var col int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_name='kb_criteria' AND column_name='workspace_id'`,
	).Scan(&col); err != nil {
		t.Fatalf("col check: %v", err)
	}
	if col != 0 {
		t.Fatalf("after down: kb_criteria.workspace_id should be dropped, still present")
	}

	// Up 0064 again: composite schema restored, card + criterion intact (I1).
	if err := postgres.RunMigrationsToVersion(dsn, 64); err != nil {
		t.Fatalf("up to 64: %v", err)
	}
	// The repository below reads today's columns, so it needs today's schema.
	finishDownUpRoundTrip(t, dsn)
	got, err := repo.GetCard(ctx, "CD-300")
	if err != nil {
		t.Fatalf("get after down/up: %v", err)
	}
	if got.Title != "Idem" || len(got.Criteria) != 1 {
		t.Fatalf("I1: data lost across down/up: title=%q criteria=%d", got.Title, len(got.Criteria))
	}
}

// TestCompositePK_DownBlockedOnCrossWorkspaceDuplicate covers I5: when an id
// spans >1 workspace the 0064 down must abort rather than collapse to a global PK.
func TestCompositePK_DownBlockedOnCrossWorkspaceDuplicate(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	a := postgres.NewPgCardRepo(pool, "ws-dup-a")
	b := postgres.NewPgCardRepo(pool, "ws-dup-b")
	if err := a.SaveCard(ctx, cpkCard("CD-400", "ws-dup-a", "A", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save a: %v", err)
	}
	if err := b.SaveCard(ctx, cpkCard("CD-400", "ws-dup-b", "B", kanban.PriorityHigh)); err != nil {
		t.Fatalf("save b: %v", err)
	}
	err := postgres.RunMigrationsToVersion(dsn, 63)
	if err == nil {
		t.Fatalf("I5: expected down 0064 to be blocked by the cross-workspace guard")
	}
	if !strings.Contains(err.Error(), "multiple workspaces") {
		t.Fatalf("I5: expected cross-workspace guard error, got %v", err)
	}
}

