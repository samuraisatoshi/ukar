//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func TestPgGateRepoRegisterAndRead(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	cards := postgres.NewPgCardRepo(pool, kbWorkspace)
	gates := postgres.NewPgGateRepo(pool, kbWorkspace)

	// Gate.card_id FK requires the card to exist.
	if err := cards.SaveCard(ctx, kbTestCard("CD-G1")); err != nil {
		t.Fatalf("save card: %v", err)
	}

	g, err := kanban.NewGate("CD-G1", "doing", "build", "", true, nil)

	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	if err := gates.SaveGate(ctx, g); err != nil {
		t.Fatalf("save gate: %v", err)
	}

	// Resolve the gate with evidence.
	g.Status = kanban.GatePassed
	g.Evidence = "go build + go vet pass"
	g.ResolvedAt = time.Unix(1700005000, 0).UTC()
	if err := gates.SaveGate(ctx, g); err != nil {
		t.Fatalf("resolve gate: %v", err)
	}

	// A second gate in another phase.
	g2, _ := kanban.NewGate("CD-G1", "review", "self-review", "", true, nil)

	_ = gates.SaveGate(ctx, g2)

	all, err := gates.ListGates(ctx, "CD-G1")
	if err != nil || len(all) != 2 {
		t.Fatalf("list gates: n=%d err=%v", len(all), err)
	}

	doingGates, err := gates.ListGatesByPhase(ctx, "CD-G1", "doing")
	if err != nil || len(doingGates) != 1 {
		t.Fatalf("list by phase: n=%d err=%v", len(doingGates), err)
	}
	got := doingGates[0]
	if got.Status != kanban.GatePassed || got.Evidence != "go build + go vet pass" || got.ResolvedAt.IsZero() {
		t.Errorf("gate not persisted correctly: %+v", got)
	}
	// Regression guard (CD-PGINT-FIX / migration 0113): queryGates never
	// scanned the "required" column (which didn't exist at all before 0113),
	// so Required silently defaulted to false for every gate loaded from
	// Postgres and Blocks() never blocked anything, regardless of status.
	// A passed gate's Blocks()==false is insensitive to Required's value
	// (true or false gives the same answer here), which is exactly why this
	// bug went undetected — assert Required round-trips as true directly,
	// and prove Blocks() is actually sensitive to it with a pending gate.
	if !got.Required {
		t.Error("Required must round-trip as true (was silently dropped before migration 0113)")
	}
	if got.Blocks() {
		t.Error("passed gate must not block")
	}

	pending, _ := kanban.NewGate("CD-G1", "review", "lint", "", true, nil)
	if err := gates.SaveGate(ctx, pending); err != nil {
		t.Fatalf("save pending gate: %v", err)
	}
	reviewGates, err := gates.ListGatesByPhase(ctx, "CD-G1", "review")
	if err != nil {
		t.Fatalf("list review gates: %v", err)
	}
	var gotPending kanban.Gate
	for _, g := range reviewGates {
		if g.Name == "lint" {
			gotPending = g
		}
	}
	if !gotPending.Blocks() {
		t.Error("a pending required gate loaded from Postgres must block — this is the exact case migration 0113 fixes")
	}
}

func TestPgBoardRepoColumnsAndWIP(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	cards := postgres.NewPgCardRepo(pool, kbWorkspace)
	board := postgres.NewPgBoardRepo(pool, kbWorkspace)

	// Seed two columns with WIP limits.
	if _, err := pool.Exec(ctx,
		`INSERT INTO kb_columns (workspace_id, status, title, wip_limit, position)
		 VALUES ($1,'doing','Doing',3,3), ($1,'review','Review',0,4)`, kbWorkspace); err != nil {
		t.Fatalf("seed columns: %v", err)
	}

	b, err := board.GetBoard(ctx, kbWorkspace)
	if err != nil || len(b.Columns) != 2 {
		t.Fatalf("get board: n=%d err=%v", len(b.Columns), err)
	}
	doingCol, ok := b.ColumnFor(kanban.StatusDoing)
	if !ok || doingCol.Limit != 3 {
		t.Errorf("doing column wip limit: %+v ok=%v", doingCol, ok)
	}
	reviewCol, _ := b.ColumnFor(kanban.StatusReview)
	if !reviewCol.Limit.Unlimited() {
		t.Error("review column should be unlimited (0)")
	}

	// Two cards in doing -> CountInColumn == 2; limit 3 not exceeded at 3, is at 4.
	for _, id := range []string{"CD-W1", "CD-W2"} {
		c := kbTestCard(id)
		c.Status = kanban.StatusDoing
		if err := cards.SaveCard(ctx, c); err != nil {
			t.Fatalf("save %s: %v", id, err)
		}
	}
	n, err := board.CountInColumn(ctx, kanban.StatusDoing)
	if err != nil || n != 2 {
		t.Fatalf("count in column: n=%d err=%v", n, err)
	}
	// Prospective placement check uses domain WIPLimit.Exceeds.
	if doingCol.Limit.Exceeds(n + 1) {
		t.Error("placing a 3rd card must not exceed limit 3")
	}
	if !doingCol.Limit.Exceeds(n + 2) {
		t.Error("placing a 4th card must exceed limit 3")
	}
}
