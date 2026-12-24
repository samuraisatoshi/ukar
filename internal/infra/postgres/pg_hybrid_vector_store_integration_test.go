package postgres

import (
	"context"
	"os"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

func unitVec(axis int) []float32 {
	v := make([]float32, vector.Dimensions)
	v[axis] = 1.0
	return v
}

func TestPgHybridVectorStore_RRFAndTenantIsolation(t *testing.T) {
	dsn := os.Getenv("UKAR_POSTGRES_DSN")
	if dsn == "" {
		dsn = "postgres://ukar@localhost:5432/ukar?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := NewPool(ctx, Config{DSN: dsn})
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	wsA := "test-hybrid-ws-a"
	wsB := "test-hybrid-ws-b"
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM embeddings WHERE workspace_id IN ($1, $2)`, wsA, wsB)
	}()

	store := NewVectorStore(pool)
	items := []vector.Embedding{
		{
			ID:          wsA + ":exact",
			WorkspaceID: wsA,
			Namespace:   "code",
			Vector:      unitVec(1), // orthogonal to query vector unitVec(0)
			Metadata: map[string]string{
				"_text":      "func ReconcileLedger validates BR-LEDGER-01 double entry balance",
				"fqn":        "pkg/ledger.ReconcileLedger",
				"source":     "pkg/ledger/reconcile.go",
				"rule_ids":   "BR-LEDGER-01",
				"capability": "CAP-LEDGER",
			},
		},
		{
			ID:          wsA + ":vec",
			WorkspaceID: wsA,
			Namespace:   "code",
			Vector:      unitVec(0), // exact cosine match to query vector
			Metadata: map[string]string{
				"_text":      "func HelperFormat prints invoice numbers",
				"fqn":        "pkg/ui.HelperFormat",
				"source":     "pkg/ui/format.go",
				"capability": "CAP-UI",
			},
		},
		{
			ID:          wsB + ":secret",
			WorkspaceID: wsB,
			Namespace:   "code",
			Vector:      unitVec(0),
			Metadata: map[string]string{
				"_text":      "func ReconcileLedger validates BR-LEDGER-01 in OTHER TENANT",
				"fqn":        "pkg/ledger.ReconcileLedger",
				"source":     "pkg/ledger/reconcile.go",
				"rule_ids":   "BR-LEDGER-01",
				"capability": "CAP-LEDGER",
			},
		},
	}
	if err := store.Upsert(ctx, items...); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	// 1. Fail-closed on empty workspace.
	if _, err := store.SearchHybrid(ctx, vector.HybridQuery{QueryText: "ReconcileLedger", K: 5}); err != vector.ErrEmptyWorkspace {
		t.Fatalf("expected ErrEmptyWorkspace, got %v", err)
	}

	// 2. Hybrid query finds exact symbol + rule ID in wsA and NEVER leaks wsB.
	matches, err := store.SearchHybrid(ctx, vector.HybridQuery{
		WorkspaceID: wsA,
		Namespace:   "code",
		QueryText:   "ReconcileLedger BR-LEDGER-01",
		QueryVector: unitVec(0),
		K:           10,
	})
	if err != nil {
		t.Fatalf("SearchHybrid: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("expected matches")
	}
	if matches[0].ID != wsA+":exact" {
		t.Fatalf("expected RRF winner %s:exact (fts+trgm), got %+v", wsA, matches[0])
	}
	for _, m := range matches {
		if m.ID == wsB+":secret" {
			t.Fatalf("cross-workspace leakage detected: %+v", m)
		}
	}

	// 3. Metadata pre-filter restricts results in SQL.
	filtered, err := store.SearchHybrid(ctx, vector.HybridQuery{
		WorkspaceID:    wsA,
		Namespace:      "code",
		QueryVector:    unitVec(0),
		MetadataFilter: map[string]string{"capability": "CAP-LEDGER"},
		K:              5,
	})
	if err != nil {
		t.Fatalf("SearchHybrid metadata filter: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != wsA+":exact" {
		t.Fatalf("expected only %s:exact, got %+v", wsA, filtered)
	}

	// 4. SearchFiltered enforces workspace + namespace + source in SQL.
	byFile, err := store.SearchFiltered(ctx, wsA, "code", "pkg/ledger/reconcile.go", unitVec(0), 5)
	if err != nil {
		t.Fatalf("SearchFiltered: %v", err)
	}
	if len(byFile) != 1 || byFile[0].ID != wsA+":exact" {
		t.Fatalf("expected only %s:exact from SearchFiltered, got %+v", wsA, byFile)
	}
}
