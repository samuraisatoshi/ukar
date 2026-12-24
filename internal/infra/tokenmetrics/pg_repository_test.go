// CD-670 — PostgreSQL integration test for idempotent token ingestion.
// Gated by UKAR_PG_DSN: skipped when no database is available (unit runs stay green),
// run green against the live DB to validate the CD-669 invariants on real SQL.
// It is the dedup (ON CONFLICT on the partial unique index) that this exercises —
// a fake repo could not, since the guarantee lives in the database, not in Go.
package tokenmetrics_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	tm "github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
	tmpg "github.com/samuraisatoshi/ukar/internal/infra/tokenmetrics"
)

// TestPgRepositoryIdempotentSave reproduces the concrete CD-669 model instance
// (r1=10/c1, r2=20/c1, r3=5/c2) with r1 RE-DELIVERED, and asserts the proven
// invariants hold on real Postgres: NoDoubleCount (c1 != 40), Conservation
// (c1 = 30 over the 2 distinct recorded ids), idempotent return, and the AC3
// legacy path (empty request_id always inserts).
func TestPgRepositoryIdempotentSave(t *testing.T) {
	dsn := os.Getenv("UKAR_PG_DSN")
	if dsn == "" {
		t.Skip("UKAR_PG_DSN not set; skipping PG integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	repo, err := tmpg.NewPgRepository(ctx, pool)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}

	const (
		c1  = "CD670IT-c1"
		c2  = "CD670IT-c2"
		ag  = "CD670IT-agent"
		mdl = "claude-haiku-4-5-20251001"
	)
	// Self-cleaning + isolated via the unique agent marker.
	cleanup := func() { _, _ = pool.Exec(ctx, `DELETE FROM token_records WHERE agent_id = $1`, ag) }
	cleanup()
	defer cleanup()

	uc := tm.NewUseCases(repo)
	rec := func(reqID, card string, in int64) tm.TokenRecord {
		t.Helper()
		r, e := uc.Record(ctx, tm.RecordCmd{RequestID: reqID, AgentID: ag, CardID: card, Model: mdl, InputTokens: in})
		if e != nil {
			t.Fatalf("record %s: %v", reqID, e)
		}
		return r
	}
	cardRep := func(card string) tm.CardReport {
		t.Helper()
		rows, e := repo.CardReport(ctx, card)
		if e != nil {
			t.Fatalf("card-report %s: %v", card, e)
		}
		if len(rows) != 1 {
			t.Fatalf("card-report %s: want 1 row, got %d", card, len(rows))
		}
		return rows[0]
	}

	first := rec("CD670IT-r1", c1, 10)
	dup := rec("CD670IT-r1", c1, 10) // re-delivery — must be a no-op
	rec("CD670IT-r2", c1, 20)
	rec("CD670IT-r3", c2, 5)

	// Idempotent return: the duplicate Save returns the originally-persisted row.
	if dup.ID != first.ID {
		t.Errorf("dedup: duplicate request_id returned ID %d, want existing %d", dup.ID, first.ID)
	}

	// NoDoubleCount + Conservation: c1 = 30 over 2 distinct rows, not 40 over 3.
	if r := cardRep(c1); r.TotalInput != 30 || r.RecordCount != 2 {
		t.Errorf("c1: got input=%d count=%d, want input=30 count=2 (NoDoubleCount/Conservation)", r.TotalInput, r.RecordCount)
	}
	if r := cardRep(c2); r.TotalInput != 5 || r.RecordCount != 1 {
		t.Errorf("c2: got input=%d count=%d, want input=5 count=1", r.TotalInput, r.RecordCount)
	}

	// AC3 legacy: empty request_id is outside the partial unique index → always inserts.
	rec("", c2, 1)
	rec("", c2, 1)
	if r := cardRep(c2); r.RecordCount != 3 {
		t.Errorf("legacy empty request_id: c2 count=%d, want 3 (r3 + two always-insert rows)", r.RecordCount)
	}
}

