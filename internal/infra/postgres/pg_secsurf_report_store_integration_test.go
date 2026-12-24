//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestSecSurfReportStore: save and get keep the exact bytes; the same key with other bytes is refused.
func TestSecSurfReportStore(t *testing.T) {
	base := os.Getenv(confTestDSNEnv)
	if base == "" {
		t.Skipf("%s is not set", confTestDSNEnv)
	}
	pool := localDBBoot(t, base)
	store := postgres.NewPgSecSurfReportStore(pool)
	ctx := context.Background()
	rep := secsurface.Report{Key: "WS@abc#r#t#i#e", Workspace: "WS", Commit: "abc", Summary: secsurface.Summary{Fail: 1}}
	raw := []byte(`{"key":"WS@abc#r#t#i#e","z":1,"a":2}`)
	if err := store.Save(ctx, rep, raw); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := store.Save(ctx, rep, raw); err != nil {
		t.Fatalf("a second save of the same report must pass: %v", err)
	}
	got, found, err := store.Get(ctx, rep.Key)
	if err != nil || !found || string(got) != string(raw) {
		t.Fatalf("get: %q %v %v", got, found, err)
	}
	if err := store.Save(ctx, rep, []byte(`{"other":true}`)); err == nil {
		t.Errorf("the same key with another report must be refused")
	}
	if _, found, err := store.Get(ctx, "absent"); err != nil || found {
		t.Errorf("absent key: %v %v", found, err)
	}
	var clean bool
	if err := pool.QueryRow(ctx, `SELECT clean FROM secsurf_reports WHERE report_key = $1`, rep.Key).Scan(&clean); err != nil || clean {
		t.Errorf("clean column: %v %v", clean, err)
	}
}
