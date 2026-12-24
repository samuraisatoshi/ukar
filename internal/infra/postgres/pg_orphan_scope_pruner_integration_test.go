//go:build integration

package postgres_test

// Orphan-layer pruning against a real (ephemeral) Postgres. Rules under test:
// 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

var syntaxMode = domainmap.ExtractModeSyntax

func orphanBoot(t *testing.T) (*pgxpool.Pool, *postgres.PgUnitOfWork, *postgres.PgOrphanScopePruner) {
	t.Helper()
	pool, _, _ := dmBoot(t)
	return pool, postgres.NewPgUnitOfWork(pool), postgres.NewPgOrphanScopePruner(pool)
}

func persistLayer(t *testing.T, uow *postgres.PgUnitOfWork, ws, key string, entities []domainmap.CodeEntity, rels []domainmap.Relation, files []string) {
	t.Helper()
	scope := domainmap.ScopeState{WorkspaceID: ws, ScopeKey: key, LastMode: syntaxMode, FileList: files}
	if err := uow.Persist(context.Background(), entities, rels, scopeSnapshot(ws), scope); err != nil {
		t.Fatalf("persist layer %q: %v", key, err)
	}
}

func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func entityCount(t *testing.T, pool *pgxpool.Pool, ws string) int {
	return countRows(t, pool, `SELECT count(*) FROM dm_entities WHERE workspace_id = $1`, ws)
}

func hasEntity(t *testing.T, pool *pgxpool.Pool, ws, fqn string) bool {
	return countRows(t, pool, `SELECT count(*) FROM dm_entities WHERE workspace_id = $1 AND fqn = $2`, ws, fqn) == 1
}

func hasScope(t *testing.T, pool *pgxpool.Pool, ws, key string) bool {
	return countRows(t, pool, `SELECT count(*) FROM dm_scope_state WHERE workspace_id = $1 AND scope_key = $2`, ws, key) == 1
}

func relationsFrom(t *testing.T, pool *pgxpool.Pool, ws, fqn string) int {
	return countRows(t, pool, `SELECT count(*) FROM dm_relations WHERE workspace_id = $1 AND from_fqn = $2`, ws, fqn)
}

// TestOrphanPrune_RemovesOnlyExclusiveFilesAndTheirRelations covers criteria
// 1, 4 and 5: a file also listed by a surviving layer stays, the rest goes.
func TestOrphanPrune_RemovesOnlyExclusiveFilesAndTheirRelations(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	ctx := context.Background()
	const ws = "orphan-ws"
	survivor := domainmap.ComputeScopeKey("/repo", "", syntaxMode)
	orphan := domainmap.ComputeScopeKey("/repo/.ukar/worktrees/CD-1", "go", syntaxMode)

	// Real residue is older than the live layers: the live layer is persisted last.
	persistLayer(t, uow, ws, orphan,
		[]domainmap.CodeEntity{scopedEntity("wt.A", "o1.go", ws), scopedEntity("wt.B", "o2.go", ws)},
		[]domainmap.Relation{
			testRelation(ws, "wt.A", "live.A", domainmap.RelationKindCalls),
			testRelation(ws, "wt.B", "wt.A", domainmap.RelationKindCalls),
		},
		[]string{"o1.go", "o2.go", "shared.go"})
	persistLayer(t, uow, ws, survivor,
		[]domainmap.CodeEntity{scopedEntity("live.A", "s.go", ws), scopedEntity("shared.X", "shared.go", ws)},
		[]domainmap.Relation{testRelation(ws, "shared.X", "live.A", domainmap.RelationKindCalls)},
		[]string{"s.go", "shared.go"})

	report, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, true)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}

	if !report.Applied || len(report.Layers) != 1 {
		t.Fatalf("report = %+v, want one applied layer", report)
	}
	l := report.Layers[0]
	if l.Root != "/repo/.ukar/worktrees/CD-1" || l.Language != "go" || l.Files != 2 || l.Entities != 2 || l.Relations != 2 {
		t.Errorf("layer = %+v, want root/lang parsed and 2 files, 2 entities, 2 relations", l)
	}
	if report.Files != 2 || report.Entities != 2 || report.Relations != 2 {
		t.Errorf("totals = %d/%d/%d, want 2/2/2", report.Files, report.Entities, report.Relations)
	}

	for _, fqn := range []string{"live.A", "shared.X"} {
		if !hasEntity(t, pool, ws, fqn) {
			t.Errorf("entity %q belongs to the surviving layer and must stay", fqn)
		}
	}
	for _, fqn := range []string{"wt.A", "wt.B"} {
		if hasEntity(t, pool, ws, fqn) {
			t.Errorf("entity %q was exclusive to the orphan layer and must be gone", fqn)
		}
	}
	if relationsFrom(t, pool, ws, "wt.A") != 0 || relationsFrom(t, pool, ws, "wt.B") != 0 {
		t.Error("relations whose source entity was removed must be gone")
	}
	if relationsFrom(t, pool, ws, "shared.X") != 1 {
		t.Error("relation of a surviving entity must stay")
	}
	if hasScope(t, pool, ws, orphan) || !hasScope(t, pool, ws, survivor) {
		t.Error("orphan layer row must be gone and the surviving layer row must stay")
	}
}

// TestOrphanPrune_PreviewEqualsApplyAndIsIdempotent covers criteria 2 and 5.
func TestOrphanPrune_PreviewEqualsApplyAndIsIdempotent(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	ctx := context.Background()
	const ws = "orphan-preview-ws"
	orphan := domainmap.ComputeScopeKey("/gone", "", syntaxMode)
	persistLayer(t, uow, ws, orphan,
		[]domainmap.CodeEntity{scopedEntity("gone.A", "g1.go", ws), scopedEntity("gone.B", "g2.go", ws)},
		[]domainmap.Relation{testRelation(ws, "gone.A", "gone.B", domainmap.RelationKindCalls)},
		[]string{"g1.go", "g2.go"})

	preview, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, false)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Applied || preview.Entities != 2 || preview.Relations != 1 {
		t.Fatalf("preview = %+v, want not applied, 2 entities, 1 relation", preview)
	}
	if entityCount(t, pool, ws) != 2 || !hasScope(t, pool, ws, orphan) || relationsFrom(t, pool, ws, "gone.A") != 1 {
		t.Fatal("a preview must leave every row in place")
	}

	applied, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, true)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	preview.Applied = true
	if !reflect.DeepEqual(preview, applied) {
		t.Errorf("preview and apply differ:\n preview=%+v\n apply  =%+v", preview, applied)
	}
	if entityCount(t, pool, ws) != 0 || hasScope(t, pool, ws, orphan) {
		t.Fatal("apply must remove the layer and its entities")
	}

	again, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, true)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if len(again.Layers) != 0 || again.Entities != 0 || again.Relations != 0 {
		t.Errorf("a second run must remove nothing, got %+v", again)
	}
}

// TestOrphanPrune_TwoOrphanLayersShareAFile counts the shared file once and
// removes it with the first layer in key order.
func TestOrphanPrune_TwoOrphanLayersShareAFile(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	const ws = "orphan-shared-ws"
	kSyn := domainmap.ComputeScopeKey("/gone", "go", syntaxMode)
	kType := domainmap.ComputeScopeKey("/gone", "go", domainmap.ExtractModeTypeCheck)
	persistLayer(t, uow, ws, kSyn, []domainmap.CodeEntity{scopedEntity("gone.A", "a.go", ws)}, nil, []string{"a.go"})
	persistLayer(t, uow, ws, kType, []domainmap.CodeEntity{scopedEntity("gone.A", "a.go", ws)}, nil, []string{"a.go"})

	report, err := pruner.PruneOrphanScopes(context.Background(), ws, []string{kType, kSyn}, true)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(report.Layers) != 2 || report.Files != 1 || report.Entities != 1 {
		t.Fatalf("report = %+v, want 2 layers and the shared file counted once", report)
	}
	if report.Layers[0].ScopeKey != kSyn || report.Layers[0].Entities != 1 || report.Layers[1].Entities != 0 {
		t.Errorf("the shared file must be attributed to the first layer in key order, got %+v", report.Layers)
	}
	if entityCount(t, pool, ws) != 0 || hasScope(t, pool, ws, kSyn) || hasScope(t, pool, ws, kType) {
		t.Error("both orphan layers must be gone")
	}
}

// TestOrphanPrune_OtherWorkspaceUntouchedAndUnknownKeyIgnored checks isolation.
func TestOrphanPrune_OtherWorkspaceUntouchedAndUnknownKeyIgnored(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	const wsA, wsB = "orphan-iso-a", "orphan-iso-b"
	key := domainmap.ComputeScopeKey("/gone", "go", syntaxMode)
	for _, ws := range []string{wsA, wsB} {
		persistLayer(t, uow, ws, key, []domainmap.CodeEntity{scopedEntity("gone.A", "a.go", ws)}, nil, []string{"a.go"})
	}

	missing := domainmap.ComputeScopeKey("/never-analyzed", "go", syntaxMode)
	report, err := pruner.PruneOrphanScopes(context.Background(), wsA, []string{key, missing}, true)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(report.Layers) != 1 || report.Entities != 1 {
		t.Fatalf("a key without a stored layer must be ignored, got %+v", report)
	}
	if entityCount(t, pool, wsA) != 0 || entityCount(t, pool, wsB) != 1 || !hasScope(t, pool, wsB, key) {
		t.Error("only the requested workspace may change")
	}
}

// TestOrphanPrune_BatchesLargeLayers removes more files than one batch holds.
func TestOrphanPrune_BatchesLargeLayers(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	const ws = "orphan-batch-ws"
	const total = 4500
	key := domainmap.ComputeScopeKey("/gone", "go", syntaxMode)
	entities := make([]domainmap.CodeEntity, 0, total)
	files := make([]string, 0, total)
	for i := 0; i < total; i++ {
		file := fmt.Sprintf("f%05d.go", i)
		entities = append(entities, scopedEntity(fmt.Sprintf("gone.E%05d", i), file, ws))
		files = append(files, file)
	}
	persistLayer(t, uow, ws, key, entities, nil, files)

	report, err := pruner.PruneOrphanScopes(context.Background(), ws, []string{key}, true)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if report.Files != total || report.Entities != total {
		t.Fatalf("report = %+v, want %d files and entities", report, total)
	}
	if entityCount(t, pool, ws) != 0 {
		t.Error("every batch must have been removed")
	}
}

func entityFile(t *testing.T, pool *pgxpool.Pool, ws, fqn string) string {
	t.Helper()
	var file string
	if err := pool.QueryRow(context.Background(), `SELECT file FROM dm_entities WHERE workspace_id = $1 AND fqn = $2`, ws, fqn).Scan(&file); err != nil {
		t.Fatalf("file of %q: %v", fqn, err)
	}
	return file
}

// TestOrphanPrune_CollidingFQNIsKeptUntilTheLiveLayerIsReanalyzed covers the
// case the card exists for: a worktree of the same repo yields the SAME FQN as
// the live checkout (module-style FQNs), and because the last analysis wins the
// entity row, an orphan layer analyzed AFTER the live one owns that row. The
// run must block that layer, keep the entity, and name the layer to re-analyze.
func TestOrphanPrune_CollidingFQNIsKeptUntilTheLiveLayerIsReanalyzed(t *testing.T) {
	pool, uow, pruner := orphanBoot(t)
	ctx := context.Background()
	const ws = "orphan-collision-ws"
	live := domainmap.ComputeScopeKey("/repo", "go", syntaxMode)
	orphan := domainmap.ComputeScopeKey("/repo/.ukar/worktrees/W", "go", syntaxMode)
	liveX := scopedEntity("ukar.X", "/repo/a.go", ws)

	persistLayer(t, uow, ws, live, []domainmap.CodeEntity{liveX}, nil, []string{"/repo/a.go"})
	persistLayer(t, uow, ws, orphan,
		[]domainmap.CodeEntity{
			scopedEntity("ukar.X", "/repo/.ukar/worktrees/W/a.go", ws),
			scopedEntity("ukar.Y", "/repo/.ukar/worktrees/W/only.go", ws),
		}, nil, []string{"/repo/.ukar/worktrees/W/a.go", "/repo/.ukar/worktrees/W/only.go"})
	if got := entityFile(t, pool, ws, "ukar.X"); got != "/repo/.ukar/worktrees/W/a.go" {
		t.Fatalf("setup: the orphan analysis must own the row of ukar.X, file=%q", got)
	}

	for _, apply := range []bool{false, true} {
		report, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, apply)
		if err != nil {
			t.Fatalf("prune apply=%v: %v", apply, err)
		}
		if len(report.Layers) != 0 || len(report.Blocked) != 1 || report.Entities != 0 {
			t.Fatalf("apply=%v report = %+v, want the orphan layer blocked and nothing removed", apply, report)
		}
		if b := report.Blocked[0]; b.Root != "/repo/.ukar/worktrees/W" || len(b.Reanalyze) != 1 || b.Reanalyze[0].Root != "/repo" || b.Reanalyze[0].Language != "go" {
			t.Fatalf("blocked = %+v, want it to name /repo (go) to re-analyze", b)
		}
		if !hasEntity(t, pool, ws, "ukar.X") || !hasEntity(t, pool, ws, "ukar.Y") || !hasScope(t, pool, ws, orphan) {
			t.Fatalf("apply=%v must remove nothing while the layer is blocked", apply)
		}
	}

	// Re-analyzing the live layer takes the row of ukar.X back and makes it newer.
	persistLayer(t, uow, ws, live, []domainmap.CodeEntity{liveX}, nil, []string{"/repo/a.go"})
	if got := entityFile(t, pool, ws, "ukar.X"); got != "/repo/a.go" {
		t.Fatalf("re-analysis must restore the live file, got %q", got)
	}

	report, err := pruner.PruneOrphanScopes(ctx, ws, []string{orphan}, true)
	if err != nil {
		t.Fatalf("prune after re-analysis: %v", err)
	}
	if len(report.Blocked) != 0 || len(report.Layers) != 1 || report.Layers[0].Entities != 1 {
		t.Fatalf("report = %+v, want the layer removed with only its own entity (ukar.Y)", report)
	}
	if !hasEntity(t, pool, ws, "ukar.X") || hasEntity(t, pool, ws, "ukar.Y") || hasScope(t, pool, ws, orphan) {
		t.Error("the live ukar.X must survive, the worktree-only ukar.Y and the orphan layer must go")
	}
}
