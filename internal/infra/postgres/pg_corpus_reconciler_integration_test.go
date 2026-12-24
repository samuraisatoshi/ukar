//go:build integration

package postgres_test

// Search-corpus reconcile against a real (ephemeral) Postgres. Rules under test:
// 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decision 2 and 9).

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// revChunk seeds one search-corpus chunk of (ws, fqn) carrying the given document revision;
// rev "" seeds a legacy chunk with no revision tag at all.
func revChunk(t *testing.T, pool *pgxpool.Pool, ws, fqn string, index int, rev string) string {
	t.Helper()
	meta := fmt.Sprintf(`{"domain_map":"true","workspace_id":%q,"entity_id":%q,"entity_fqn":%q,"_index":%q`, ws, fqn, fqn, fmt.Sprint(index))
	if rev != "" {
		meta += fmt.Sprintf(`,%q:%q`, domainmap.DocRevisionTag, rev)
	}
	meta += "}"
	id := fmt.Sprintf("%s#%d", fqn, index)
	if ws == "rec-other" { // ids are global: keep the other workspace's rows apart
		id = ws + "/" + id
	}
	putVector(t, pool, id, "", "code", meta, vecLit(1, 0))
	return id
}

func requireIDs(t *testing.T, pool *pgxpool.Pool, want map[string]bool, label string) {
	t.Helper()
	ids := vectorIDs(t, pool)
	for id, mustExist := range want {
		if ids[id] != mustExist {
			t.Errorf("%s: chunk %q exists=%v, want %v", label, id, ids[id], mustExist)
		}
	}
}

// TestCorpusReconcile_TrimsStaleRevisionsAndVanishedAndNothingElse covers the safety side:
// only chunks of the workspace's own corpus that are stale go; the rest of the table stays.
func TestCorpusReconcile_TrimsStaleRevisionsAndVanishedAndNothingElse(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws, other = "rec-ws", "rec-other"

	for _, fqn := range []string{"pkg.Shrunk", "pkg.Legacy", "pkg.Fresh", "pkg.Skipped"} {
		saveEntity(t, pool, ws, fqn, false)
	}
	saveEntity(t, pool, other, "pkg.Shrunk", false)

	want := map[string]bool{}
	// A document that shrank from six chunks to one: the run rewrote #0 with the new revision.
	want[revChunk(t, pool, ws, "pkg.Shrunk", 0, "new")] = true
	for i := 1; i <= 5; i++ {
		want[revChunk(t, pool, ws, "pkg.Shrunk", i, "old")] = false
	}
	// Legacy tail: written before revisions existed, so no tag.
	want[revChunk(t, pool, ws, "pkg.Legacy", 0, "new")] = true
	want[revChunk(t, pool, ws, "pkg.Legacy", 1, "")] = false
	// A document that did not change: every chunk carries the run's revision.
	want[revChunk(t, pool, ws, "pkg.Fresh", 0, "same")] = true
	want[revChunk(t, pool, ws, "pkg.Fresh", 1, "same")] = true
	// An entity the run skipped (not in revisions): untouched even with an old revision.
	want[revChunk(t, pool, ws, "pkg.Skipped", 0, "older")] = true
	// An entity that no longer exists: its chunks go, whatever their revision.
	want[revChunk(t, pool, ws, "pkg.Gone", 0, "new")] = false
	// Another workspace's chunks with the very same entity name, and non-corpus vectors.
	want[revChunk(t, pool, other, "pkg.Shrunk", 3, "old")] = true
	putVector(t, pool, "vault-doc#0", ws, "vault", `{}`, vecLit(1, 0))
	putVector(t, pool, "kb-entry#0", ws, "kb", `{}`, vecLit(1, 0))
	want["vault-doc#0"], want["kb-entry#0"] = true, true

	rec := postgres.NewPgCorpusReconciler(pool)
	revisions := map[string]string{"pkg.Shrunk": "new", "pkg.Legacy": "new", "pkg.Fresh": "same"}
	report, err := rec.ReconcileCorpus(ctx, ws, revisions)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.StaleRevision != 6 || report.Vanished != 1 || report.RevisionStatements != 1 || report.More {
		t.Errorf("report = %+v, want 6 stale revision chunks, 1 vanished, 1 statement, no more", report)
	}
	requireIDs(t, pool, want, "after reconcile")

	again, err := rec.ReconcileCorpus(ctx, ws, revisions)
	if err != nil || again.Total() != 0 {
		t.Errorf("second reconcile = %+v, err %v; want an idempotent no-op", again, err)
	}
}

// Without revisions the reconcile must not guess: an empty map removes only vanished chunks.
func TestCorpusReconcile_NoRevisionsNeverDeletesChunksOfExistingEntities(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "rec-ws"
	saveEntity(t, pool, ws, "pkg.Live", false)
	want := map[string]bool{
		revChunk(t, pool, ws, "pkg.Live", 0, "a"): true,
		revChunk(t, pool, ws, "pkg.Live", 1, "b"): true,
		revChunk(t, pool, ws, "pkg.Gone", 0, "a"): false,
	}

	for _, revisions := range []map[string]string{nil, {}} {
		report, err := postgres.NewPgCorpusReconciler(pool).ReconcileCorpus(ctx, ws, revisions)
		if err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if report.StaleRevision != 0 || report.RevisionStatements != 0 {
			t.Errorf("report = %+v, want no revision work without revisions", report)
		}
	}
	requireIDs(t, pool, want, "no revisions")
}

func TestCorpusReconcile_RejectsEmptyWorkspace(t *testing.T) {
	pool, _, _ := dmBoot(t)
	if _, err := postgres.NewPgCorpusReconciler(pool).ReconcileCorpus(context.Background(), " ", map[string]string{"a": "b"}); err == nil {
		t.Fatal("an empty workspace id must be rejected, not treated as every workspace")
	}
}

// deleteCounter counts the DELETE statements a pool runs against embeddings, independently
// of what the code under test reports about itself.
type deleteCounter struct{ n atomic.Int64 }

func (c *deleteCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(strings.TrimSpace(d.SQL), "DELETE FROM embeddings") {
		c.n.Add(1)
	}
	return ctx
}

func (c *deleteCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestCorpusReconcile_ManyEntitiesRunInBoundedStatements indexes 45,000 entities' worth of
// revisions: the cleanup must take ceil(45,000/20,000) = 3 statements, not 45,000, and a
// stale chunk at the start, the middle and the end of the sorted batch order must all go.
func TestCorpusReconcile_ManyEntitiesRunInBoundedStatements(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	const ws, n = "rec-ws", 45_000

	revisions := make(map[string]string, n)
	fqns := make([]string, 0, n)
	for i := 0; i < n; i++ {
		fqn := fmt.Sprintf("bulk.E%05d", i)
		revisions[fqn] = "new"
		fqns = append(fqns, fqn)
	}
	sort.Strings(fqns)
	stale := []string{fqns[0], fqns[n/2], fqns[n-1]}

	want := map[string]bool{}
	for _, fqn := range stale {
		saveEntity(t, pool, ws, fqn, false)
		want[revChunk(t, pool, ws, fqn, 0, "new")] = true
		want[revChunk(t, pool, ws, fqn, 1, "old")] = false
	}

	cfg := pool.Config().Copy()
	counter := &deleteCounter{}
	cfg.ConnConfig.Tracer = counter
	counted, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("traced pool: %v", err)
	}
	defer counted.Close()

	start := time.Now()
	report, err := postgres.NewPgCorpusReconciler(counted).ReconcileCorpus(ctx, ws, revisions)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.StaleRevision != 3 || report.Vanished != 0 {
		t.Errorf("report = %+v, want 3 stale revision chunks and no vanished", report)
	}
	wantStatements := (n + domainmap.CorpusRevisionBatch - 1) / domainmap.CorpusRevisionBatch
	if report.RevisionStatements != wantStatements || int(counter.n.Load()) != wantStatements {
		t.Errorf("revision statements: reported %d, executed %d, want %d (one per %d entities, never one per entity)",
			report.RevisionStatements, counter.n.Load(), wantStatements, domainmap.CorpusRevisionBatch)
	}
	if elapsed := time.Since(start); elapsed > 60*time.Second {
		t.Errorf("reconcile took %s for %d entities", elapsed, n)
	}
	requireIDs(t, pool, want, "after bounded reconcile")
}
