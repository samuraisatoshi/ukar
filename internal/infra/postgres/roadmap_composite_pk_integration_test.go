//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-742 (EP-074): roadmap_items/releases PK composto (id, workspace_id) + repos
// workspace-bound. I2 coexistencia, I3 reads escopados (sem cross-talk), I4 sem
// upsert cross-ws, I5 reversibilidade guardada.

func cpkRelease(id, ws, title string) roadmap.Release {
	return roadmap.Release{
		ID: id, WorkspaceID: ws, Title: title, Version: "1.0",
		Status: roadmap.ReleaseStatusPlanned, RoadmapItemIDs: []string{},
		CreatedAt: cpkTS, UpdatedAt: cpkTS,
	}
}

func cpkItem(id, ws, relID, title string) roadmap.RoadmapItem {
	return roadmap.RoadmapItem{
		ID: id, WorkspaceID: ws, ReleaseID: relID, Title: title,
		Status: roadmap.ItemStatusPlanned, EpicIDs: []string{},
		CreatedAt: cpkTS, UpdatedAt: cpkTS,
	}
}

// TestRoadmapCompositePK_Coexistence: mesmo REL-100/RM-100 em 2 workspaces coexiste;
// FindByID/ListByRelease escopados retornam o certo; upsert em A nao toca B.
func TestRoadmapCompositePK_Coexistence(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	const wsA, wsB = "ws-rmk-a", "ws-rmk-b"
	relA := postgres.NewPgReleaseRepo(pool, wsA)
	relB := postgres.NewPgReleaseRepo(pool, wsB)
	itemA := postgres.NewPgRoadmapItemRepo(pool, wsA)
	itemB := postgres.NewPgRoadmapItemRepo(pool, wsB)

	if err := relA.Save(ctx, cpkRelease("REL-100", wsA, "Rel A")); err != nil {
		t.Fatalf("save relA: %v", err)
	}
	if err := relB.Save(ctx, cpkRelease("REL-100", wsB, "Rel B")); err != nil {
		t.Fatalf("save relB: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM releases WHERE id=$1`, "REL-100").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("I2: expected 2 REL-100 rows across workspaces, got %d", n)
	}

	gotA, err := relA.FindByID(ctx, "REL-100")
	if err != nil {
		t.Fatalf("find relA: %v", err)
	}
	gotB, err := relB.FindByID(ctx, "REL-100")
	if err != nil {
		t.Fatalf("find relB: %v", err)
	}
	if gotA.Title != "Rel A" || gotB.Title != "Rel B" {
		t.Fatalf("I3: scoped reads wrong: A=%q B=%q", gotA.Title, gotB.Title)
	}

	// I4: upsert A nao toca B.
	if err := relA.Save(ctx, cpkRelease("REL-100", wsA, "Rel A v2")); err != nil {
		t.Fatalf("resave A: %v", err)
	}
	gotB2, _ := relB.FindByID(ctx, "REL-100")
	if gotB2.Title != "Rel B" {
		t.Fatalf("I4 violated: B title became %q after A upsert", gotB2.Title)
	}

	// Items: coexistencia + ListByRelease escopado sem cross-talk.
	if err := itemA.Save(ctx, cpkItem("RM-100", wsA, "REL-100", "Item A")); err != nil {
		t.Fatalf("save itemA: %v", err)
	}
	if err := itemB.Save(ctx, cpkItem("RM-100", wsB, "REL-100", "Item B")); err != nil {
		t.Fatalf("save itemB: %v", err)
	}
	gotItA, err := itemA.FindByID(ctx, "RM-100")
	if err != nil || gotItA.Title != "Item A" {
		t.Fatalf("item scoped read A wrong: %q err=%v", gotItA.Title, err)
	}
	lA, _ := itemA.ListByRelease(ctx, "REL-100")
	lB, _ := itemB.ListByRelease(ctx, "REL-100")
	if len(lA) != 1 || lA[0].Title != "Item A" {
		t.Fatalf("ListByRelease cross-talk A: %+v", lA)
	}
	if len(lB) != 1 || lB[0].Title != "Item B" {
		t.Fatalf("ListByRelease cross-talk B: %+v", lB)
	}
}

// TestRoadmapCompositePK_DownUpIdempotent: sem dup cross-ws o down 0067 passa e o
// re-up restaura o PK composto com o release intacto (I1).
func TestRoadmapCompositePK_DownUpIdempotent(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	const ws = "ws-rmk-idem"
	repo := postgres.NewPgReleaseRepo(pool, ws)
	if err := repo.Save(ctx, cpkRelease("REL-300", ws, "Idem")); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 66); err != nil {
		t.Fatalf("down to 66: %v", err)
	}
	if err := postgres.RunMigrationsToVersion(dsn, 67); err != nil {
		t.Fatalf("up to 67: %v", err)
	}
	got, err := repo.FindByID(ctx, "REL-300")
	if err != nil {
		t.Fatalf("find after down/up: %v", err)
	}
	if got.Title != "Idem" {
		t.Fatalf("I1: release lost across down/up: title=%q", got.Title)
	}
}

// TestRoadmapCompositePK_DownBlockedOnCrossWorkspaceDuplicate: id em >1 workspace -> down aborta (I5).
func TestRoadmapCompositePK_DownBlockedOnCrossWorkspaceDuplicate(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("initial up: %v", err)
	}
	ctx := context.Background()
	a := postgres.NewPgReleaseRepo(pool, "ws-rmk-dup-a")
	b := postgres.NewPgReleaseRepo(pool, "ws-rmk-dup-b")
	if err := a.Save(ctx, cpkRelease("REL-400", "ws-rmk-dup-a", "A")); err != nil {
		t.Fatalf("save a: %v", err)
	}
	if err := b.Save(ctx, cpkRelease("REL-400", "ws-rmk-dup-b", "B")); err != nil {
		t.Fatalf("save b: %v", err)
	}
	err := postgres.RunMigrationsToVersion(dsn, 66)
	if err == nil {
		t.Fatalf("I5: expected down 0067 to be blocked by cross-workspace guard")
	}
	if !strings.Contains(err.Error(), "multiple workspaces") {
		t.Fatalf("I5: expected cross-workspace guard error, got %v", err)
	}
}
