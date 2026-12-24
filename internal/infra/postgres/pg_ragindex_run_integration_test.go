//go:build integration

package postgres_test

// The whole index run — real layer planner, real chunker, real vector store, real cleanup —
// against a real (ephemeral) Postgres. Rules under test:
// 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decisions 1, 2, 3, 5, 10).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	dminfra "github.com/samuraisatoshi/ukar/internal/infra/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type runClock struct{}

func (runClock) Now() time.Time { return time.Now() }

const (
	runWS  = "run-ws"
	runWT  = "/repo/.ukar/worktrees/x"
	runDir = "/repo"
)

// indexHarness wires the index run the way the composition root does, on the real stores.
func indexHarness(t *testing.T) (*pgxpool.Pool, *postgres.PgUnitOfWork, *dmapp.RAGIndexService) {
	t.Helper()
	pool, _, _ := dmBoot(t)
	queryVec := make([]float32, 768)
	queryVec[0] = 1
	ragSvc := ragapp.NewService(chunker.New(512, 0), fixedEmbedder{vec: queryVec}, postgres.NewVectorStore(pool))
	svc := dmapp.NewRAGIndexService(postgres.NewPgEntityRepo(pool), postgres.NewPgRelationRepo(pool), dminfra.NewRAGServiceAdapter(ragSvc), runClock{})

	orphans := dmapp.NewOrphanScopeService(
		postgres.NewPgExtractStateRepo(pool),
		fixedRoots{roots: []domainmap.DomainRoot{{Name: "repo", Path: runDir}}},
		func(context.Context, string) (string, error) { return runDir, nil },
		func(string) (string, error) { return "", errors.New("unresolvable") },
		postgres.NewPgOrphanScopePruner(pool),
	)
	orphans.SetScopeStampReader(postgres.NewPgScopeStampReader(pool))
	svc.SetOrphanFileSource(orphans)
	svc.SetCorpusReconciler(postgres.NewPgCorpusReconciler(pool))
	return pool, postgres.NewPgUnitOfWork(pool), svc
}

func chunkRev(t *testing.T, pool *pgxpool.Pool, id string) (rev string, found bool) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT coalesce(metadata->>'doc_rev', '') FROM embeddings WHERE id = $1`, id).Scan(&rev)
	if err != nil {
		return "", false
	}
	return rev, true
}

// seedLegacy plants what an older rag-index left behind: a six-chunk document of live.A with no
// revision tag, the chunks of an entity that was deleted since, and the old document of the
// entity the run is about to skip.
func seedLegacy(t *testing.T, pool *pgxpool.Pool) (tails []string) {
	t.Helper()
	for i := 0; i < 6; i++ {
		id := revChunk(t, pool, runWS, "live.A", i, "")
		if i > 0 {
			tails = append(tails, id)
		}
	}
	revChunk(t, pool, runWS, "gone.X", 0, "")
	revChunk(t, pool, runWS, "wt.Only", 0, "")
	return tails
}

// TestRAGIndexRun_WorktreeAnalyzedFirstIsSkippedAndTheCorpusIsReconciled covers the happy path
// end to end: the removable worktree's own entity is skipped, the symbol shared with the live
// root is indexed (its row belongs to the live root), and the corpus ends up exact.
func TestRAGIndexRun_WorktreeAnalyzedFirstIsSkippedAndTheCorpusIsReconciled(t *testing.T) {
	pool, uow, svc := indexHarness(t)
	ctx := context.Background()
	analyze(t, uow, runWS, runWT, scopedEntity("wt.Only", runWT+"/only.go", runWS), scopedEntity("shared.Sym", runWT+"/shared.go", runWS))
	analyze(t, uow, runWS, runDir, scopedEntity("live.A", runDir+"/a.go", runWS), scopedEntity("shared.Sym", runDir+"/shared.go", runWS))
	tails := seedLegacy(t, pool)

	report, err := svc.IndexAllWithProgress(ctx, runWS, true, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if report.Indexed != 2 || report.SkippedOrphan != 1 {
		t.Errorf("report = %+v, want 2 indexed (live.A, shared.Sym) and 1 skipped (wt.Only)", report)
	}
	if report.DeletedStale != len(tails)+1 || report.MoreStale {
		t.Errorf("report = %+v, want %d stale chunks removed (5 tails + gone.X) and nothing more to do", report, len(tails)+1)
	}

	for _, fqn := range []string{"live.A", "shared.Sym"} {
		if rev, ok := chunkRev(t, pool, fqn+"#0"); !ok || rev == "" {
			t.Errorf("%s#0: found=%v rev=%q, want a fresh chunk carrying its revision", fqn, ok, rev)
		}
	}
	ids := vectorIDs(t, pool)
	for _, tail := range tails {
		if ids[tail] {
			t.Errorf("legacy tail %q of the shrunk document must be gone", tail)
		}
	}
	if ids["gone.X#0"] {
		t.Error("the chunks of an entity that no longer exists must be gone")
	}
	if !ids["wt.Only#0"] {
		t.Error("the old document of a skipped entity is the prune's to remove, not the run's")
	}
	if ids["wt.Only#1"] || len(ids) != 3 {
		t.Errorf("corpus = %v, want exactly live.A#0, shared.Sym#0 and the skipped entity's old wt.Only#0", ids)
	}

	// A forced run that finished cleanly starts the cooldown like any other.
	if _, err := svc.IndexAll(ctx, runWS, false); !errors.Is(err, domainmap.ErrReindexRateLimited) {
		t.Fatalf("the cooldown must start after a clean run, got %v", err)
	}
	// Reconciling is idempotent: a second forced run finds nothing left to remove.
	again, err := svc.IndexAllWithProgress(ctx, runWS, true, nil)
	if err != nil || again.DeletedStale != 0 || again.Indexed != 2 || again.SkippedOrphan != 1 {
		t.Fatalf("second run = %+v, err %v; want 2 indexed, 1 skipped, nothing to delete", again, err)
	}
}

// TestRAGIndexRun_WorktreeAnalyzedLastIsBlockedSoNothingIsSkipped is the same collision in the
// other write order: the live symbol's row now points into the newer worktree, so the guard
// blocks the worktree and every entity stays indexed.
func TestRAGIndexRun_WorktreeAnalyzedLastIsBlockedSoNothingIsSkipped(t *testing.T) {
	pool, uow, svc := indexHarness(t)
	analyze(t, uow, runWS, runDir, scopedEntity("live.A", runDir+"/a.go", runWS), scopedEntity("shared.Sym", runDir+"/shared.go", runWS))
	analyze(t, uow, runWS, runWT, scopedEntity("wt.Only", runWT+"/only.go", runWS), scopedEntity("shared.Sym", runWT+"/shared.go", runWS))

	report, err := svc.IndexAllWithProgress(context.Background(), runWS, true, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Indexed != 3 || report.SkippedOrphan != 0 {
		t.Fatalf("report = %+v, want all 3 entities indexed and none skipped: shared.Sym's row points into the newer worktree", report)
	}
	for _, fqn := range []string{"live.A", "shared.Sym", "wt.Only"} {
		if _, ok := chunkRev(t, pool, fqn+"#0"); !ok {
			t.Errorf("%s must be in the corpus", fqn)
		}
	}
}
