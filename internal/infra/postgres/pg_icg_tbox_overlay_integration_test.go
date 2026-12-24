//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

// TestICGTBoxOverlayEqualsFile proves that migration 0156 seeds the overlay tables equal to internal/ontology/tbox.yaml, in both directions.
// It also proves that each entity type of the migrated registry has a class.
func TestICGTBoxOverlayEqualsFile(t *testing.T) {
	base := os.Getenv(confTestDSNEnv)
	if base == "" {
		t.Skipf("set %s to run the TBox overlay test", confTestDSNEnv)
	}
	pool := localDBBoot(t, base)
	tb := (&icgapp.Service{}).TBox()

	wantClasses := map[string]string{}
	for id, c := range tb.Classes {
		wantClasses[id] = c.Parent + "|" + boolText(c.Abstract)
	}
	tboxAssertEqual(t, "icg_classes", wantClasses, tboxRows(t, pool,
		`SELECT id, coalesce(parent_id, '') || '|' || abstract::text FROM icg_classes WHERE tbox_version = $1`, tb.Version))
	tboxAssertEqual(t, "icg_type_classes", tb.Types, tboxRows(t, pool, `SELECT type_id, class_id FROM icg_type_classes`))
	tboxAssertEqual(t, "icg_relation_classes", tb.Relations, tboxRows(t, pool, `SELECT id, parent_relation FROM icg_relation_classes`))
	wantTargets := map[string]string{}
	for rel, target := range tb.RelationTargets {
		for _, id := range target.Types {
			wantTargets["type|"+id] = rel
		}
		for _, id := range target.Classes {
			wantTargets["class|"+id] = rel
		}
	}
	tboxAssertEqual(t, "icg_relation_targets", wantTargets, tboxRows(t, pool,
		`SELECT target_kind || '|' || target_id, semantic FROM icg_relation_targets`))
	wantProviders := map[string]string{}
	for provider, types := range tb.Providers {
		for _, id := range types {
			wantProviders[id] = provider
		}
	}
	tboxAssertEqual(t, "icg_type_providers", wantProviders, tboxRows(t, pool, `SELECT type_id, provider FROM icg_type_providers`))

	registry := tboxRows(t, pool, `SELECT id, label FROM icg_entity_types`)
	for id := range registry {
		if _, ok := tb.ClassOf(id); !ok {
			t.Errorf("entity type %q of the registry has no class in the TBox", id)
		}
	}
	for _, id := range []string{"cloud_sql_instance", "firebase_rtdb", "firebase_storage"} {
		if _, ok := registry[id]; !ok {
			t.Errorf("migration 0156 must add entity type %q", id)
		}
	}
}

func tboxRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", query, err)
	}
	return out
}

func tboxAssertEqual(t *testing.T, table string, file, db map[string]string) {
	t.Helper()
	for k, v := range file {
		if got, ok := db[k]; !ok || got != v {
			t.Errorf("%s: file has %q=%q, table has %q (present %v)", table, k, v, got, ok)
		}
	}
	for k := range db {
		if _, ok := file[k]; !ok {
			t.Errorf("%s: table has %q, the file does not", table, k)
		}
	}
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
