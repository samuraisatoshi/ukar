package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupOntologyRepo(t *testing.T) (context.Context, *postgres.PgOntologyRepo, string, string) {
	t.Helper()
	dsn := os.Getenv("UKAR_PG_DSN")
	if dsn == "" {
		t.Skip("UKAR_PG_DSN unset; skipping Postgres ontology integration test")
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	wsA := "test-onto-a-" + suffix
	wsB := "test-onto-b-" + suffix
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM onto_edges WHERE workspace_id IN ($1, $2)`, wsA, wsB)
		_, _ = pool.Exec(context.Background(), `DELETE FROM onto_nodes WHERE workspace_id IN ($1, $2)`, wsA, wsB)
	})
	return ctx, postgres.NewPgOntologyRepo(pool), wsA, wsB
}

func TestPgOntologyRepo_CRUDLineageAndIsolation(t *testing.T) {
	ctx, repo, wsA, wsB := setupOntologyRepo(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	obj, _ := domain.NewOntologyNode("OBJ-1", wsA, domain.NodeObjective, "Zero overdraft", "Prevent negative balances", domain.StatusPlanned, domain.CriticalityCritical, "core", nil, now)
	rule, _ := domain.NewOntologyNode("BR-1", wsA, domain.NodeBusinessRule, "Balance >= 0", "Reject debit when balance < amount", domain.StatusImplemented, domain.CriticalityCritical, "ledger", nil, now)
	if err := repo.UpsertNode(ctx, obj); err != nil {
		t.Fatalf("UpsertNode obj: %v", err)
	}
	if err := repo.UpsertNode(ctx, rule); err != nil {
		t.Fatalf("UpsertNode rule: %v", err)
	}

	// Workspace isolation: wsB must not see wsA's node.
	if _, err := repo.GetNode(ctx, wsB, "OBJ-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound across workspaces, got %v", err)
	}

	e1, _ := domain.NewOntologyEdge("", wsA, domain.EndpointOntology, "BR-1", domain.EndpointOntology, "OBJ-1", domain.RelProtects, domain.StatusVerified, domain.ProvenanceAuthored, 1.0, "doc:1", "", nil, now)
	e2, _ := domain.NewOntologyEdge("", wsA, domain.EndpointOntology, "BR-1", domain.EndpointCodeEntity, "ledger.Debit", domain.RelEnforcedBy, domain.StatusImplemented, domain.ProvenanceExtractedAST, 0.95, "ledger.go:42", "hash1", nil, now)
	e3, _ := domain.NewOntologyEdge("", wsA, domain.EndpointCodeEntity, "ledger.Debit", domain.EndpointICGEntity, "prod:cloud_sql:ledger", domain.RelReadsDatastore, domain.StatusVerified, domain.ProvenanceExtractedAST, 0.9, "ledger.go:55", "", nil, now)
	for _, e := range []domain.OntologyEdge{e1, e2, e3} {
		if err := repo.UpsertEdge(ctx, e); err != nil {
			t.Fatalf("UpsertEdge %s: %v", e.Kind, err)
		}
	}
	// Idempotent re-upsert by tuple must not fail or duplicate.
	if err := repo.UpsertEdge(ctx, e2); err != nil {
		t.Fatalf("re-upsert edge: %v", err)
	}

	lin, err := repo.Lineage(ctx, wsA, domain.EndpointOntology, "BR-1", domain.DirectionBoth, 4)
	if err != nil {
		t.Fatalf("Lineage: %v", err)
	}
	if len(lin.Hops) != 3 {
		t.Fatalf("expected 3 lineage hops (BR-1->OBJ-1, BR-1->ledger.Debit->ICG), got %d: %+v", len(lin.Hops), lin.Hops)
	}
	if len(lin.Nodes) != 2 {
		t.Fatalf("expected 2 hydrated ontology nodes, got %d", len(lin.Nodes))
	}

	if err := repo.UpdateEdgeStatus(ctx, wsA, e2.ID, domain.StatusDrifted, "hash2"); err != nil {
		t.Fatalf("UpdateEdgeStatus: %v", err)
	}
	sum, err := repo.Summary(ctx, wsA)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.TotalNodes != 2 || sum.TotalEdges != 3 || sum.Drifted != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}
