//go:build integration

package postgres_test

// Scoped reset through the real prune engine against a real (ephemeral) Postgres. Rules under
// test: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md (Decisions 4).

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type fixedRoots struct{ roots []domainmap.DomainRoot }

func (f fixedRoots) ListRoots(context.Context, string) ([]domainmap.DomainRoot, error) {
	return f.roots, nil
}

// scopedHarness wires the scoped reset service to the real layer store and the real pruner.
func scopedHarness(t *testing.T, registered ...string) (*pgxpool.Pool, *postgres.PgUnitOfWork, *dmapp.ScopedResetService) {
	t.Helper()
	pool, _, _ := dmBoot(t)
	var roots []domainmap.DomainRoot
	for _, r := range registered {
		roots = append(roots, domainmap.DomainRoot{Name: r, Path: r})
	}
	svc := dmapp.NewScopedResetService(
		postgres.NewPgExtractStateRepo(pool),
		fixedRoots{roots: roots},
		func(context.Context, string) (string, error) { return "", nil },
		func(string) (string, error) { return "", errors.New("unresolvable") },
		postgres.NewPgOrphanScopePruner(pool),
	)
	return pool, postgres.NewPgUnitOfWork(pool), svc
}

func layerOf(root string) string { return domainmap.ComputeScopeKey(root, "", syntaxMode) }

// analyze persists one root's layer, the way an analysis of that root would.
func analyze(t *testing.T, uow *postgres.PgUnitOfWork, ws, root string, entities ...domainmap.CodeEntity) {
	t.Helper()
	var files []string
	seen := map[string]bool{}
	for _, e := range entities {
		if !seen[e.File] {
			seen[e.File] = true
			files = append(files, e.File)
		}
	}
	persistLayer(t, uow, ws, layerOf(root), entities, nil, files)
}

func blockedRoots(r domainmap.OrphanPruneReport) []string {
	var out []string
	for _, b := range r.Blocked {
		for _, l := range b.Reanalyze {
			out = append(out, l.Root)
		}
	}
	return out
}

// TestScopedReset_SameEntityNameInTwoLayersInBothWriteOrders is the collision test of the
// criterion: the entity row belongs to whichever layer wrote it last, so resetting the other
// layer must not delete it, and resetting the last writer must wait for a fresher survivor.
func TestScopedReset_SameEntityNameInTwoLayersInBothWriteOrders(t *testing.T) {
	const ws = "scoped-ws"
	ctx := context.Background()

	t.Run("the reset root was written first: the shared row belongs to the survivor", func(t *testing.T) {
		pool, uow, svc := scopedHarness(t, "/repo/a", "/repo/b")
		analyze(t, uow, ws, "/repo/a", scopedEntity("a.Only", "a.go", ws), scopedEntity("shared.Sym", "a.go", ws))
		analyze(t, uow, ws, "/repo/b", scopedEntity("shared.Sym", "b.go", ws))

		report, err := svc.Run(ctx, ws, dmapp.RootSelector{Root: "/repo/a"}, true)
		if err != nil {
			t.Fatalf("reset: %v", err)
		}
		if len(report.Layers) != 1 || len(report.Blocked) != 0 {
			t.Fatalf("report = %+v, want the layer removed and nothing blocked (the survivor is newer)", report)
		}
		if !hasEntity(t, pool, ws, "shared.Sym") {
			t.Error("shared.Sym now belongs to the surviving layer and must stay")
		}
		if hasEntity(t, pool, ws, "a.Only") || hasScope(t, pool, ws, layerOf("/repo/a")) {
			t.Error("the reset root's own entity and layer must be gone")
		}
		if !hasScope(t, pool, ws, layerOf("/repo/b")) {
			t.Error("the surviving layer must stay")
		}
	})

	t.Run("the reset root was written last: blocked until the survivor is re-analyzed", func(t *testing.T) {
		pool, uow, svc := scopedHarness(t, "/repo/a", "/repo/b")
		analyze(t, uow, ws, "/repo/b", scopedEntity("shared.Sym", "b.go", ws))
		analyze(t, uow, ws, "/repo/a", scopedEntity("a.Only", "a.go", ws), scopedEntity("shared.Sym", "a.go", ws))

		report, err := svc.Run(ctx, ws, dmapp.RootSelector{Root: "/repo/a"}, true)
		if err != nil {
			t.Fatalf("reset: %v", err)
		}
		if len(report.Layers) != 0 || !reflect.DeepEqual(blockedRoots(report), []string{"/repo/b"}) {
			t.Fatalf("report = %+v, want nothing removed and /repo/b listed to re-analyze", report)
		}
		for _, fqn := range []string{"a.Only", "shared.Sym"} {
			if !hasEntity(t, pool, ws, fqn) {
				t.Errorf("%q must survive a blocked reset: the row of shared.Sym points at the reset root's file", fqn)
			}
		}
		if !hasScope(t, pool, ws, layerOf("/repo/a")) {
			t.Error("a blocked layer stays")
		}

		// Re-analyzing the survivor makes it fresher; the shared row moves to its file.
		analyze(t, uow, ws, "/repo/b", scopedEntity("shared.Sym", "b.go", ws))
		report, err = svc.Run(ctx, ws, dmapp.RootSelector{Root: "/repo/a"}, true)
		if err != nil || len(report.Layers) != 1 || len(report.Blocked) != 0 {
			t.Fatalf("after re-analysis: report=%+v err=%v, want the layer removed", report, err)
		}
		if !hasEntity(t, pool, ws, "shared.Sym") || hasEntity(t, pool, ws, "a.Only") {
			t.Error("shared.Sym stays with the survivor and a.Only goes")
		}
	})
}

// TestScopedReset_AfterAnAnalyzeAllOnlyTheOldestRootIsFreeToReset documents the limitation of
// the freshness guard: roots analyzed one after the other, as analyze-all does, leave every
// root but the first with an older survivor.
func TestScopedReset_AfterAnAnalyzeAllOnlyTheOldestRootIsFreeToReset(t *testing.T) {
	const ws = "analyze-all-ws"
	ctx := context.Background()
	pool, uow, svc := scopedHarness(t, "/repo/r1", "/repo/r2", "/repo/r3")
	for _, r := range []string{"r1", "r2", "r3"} {
		analyze(t, uow, ws, "/repo/"+r, scopedEntity(r+".Sym", r+".go", ws))
	}

	want := map[string][]string{
		"/repo/r1": nil,                      // the oldest: every survivor is newer
		"/repo/r2": {"/repo/r1"},             // r1 is older
		"/repo/r3": {"/repo/r1", "/repo/r2"}, // the newest: both are older
	}
	for root, wantBlocked := range want {
		report, err := svc.Run(ctx, ws, dmapp.RootSelector{Root: root}, false)
		if err != nil {
			t.Fatalf("preview %s: %v", root, err)
		}
		if !reflect.DeepEqual(blockedRoots(report), wantBlocked) {
			t.Errorf("preview %s: blocked by %v, want %v", root, blockedRoots(report), wantBlocked)
		}
		if (len(wantBlocked) == 0) != (len(report.Layers) == 1) {
			t.Errorf("preview %s: layers=%d with blocked=%v, want removable only when nothing blocks it", root, len(report.Layers), wantBlocked)
		}
	}
	if entityCount(t, pool, ws) != 3 {
		t.Error("a preview must delete nothing")
	}
}
