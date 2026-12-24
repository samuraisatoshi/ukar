//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestExtractStateRepoIntegration exercises PgExtractStateRepo against a real
// Postgres container (pgvector/pgvector:pg17) via Podman/Docker.
//
// Test cases:
//  1. GetAll of missing workspace → empty, non-nil slice (no error).
//  2. Save → GetAll round-trip with FileList populated.
//  3. NULL file_list: Save FileList=nil → GetAll returns FileList==nil (not []string{}).
//  4. Upsert: two Saves for the same (workspace, scope_key="") → exactly 1 row, LastMode updated.
//
// Gated by the integration build tag; skips cleanly when the container runtime
// is unavailable (e.g. CI without Podman/Docker).
func TestExtractStateRepoIntegration(t *testing.T) {
	_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")

	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg17",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()

	repo := postgres.NewPgExtractStateRepo(pool)

	// -------------------------------------------------------------------------
	// Case 1: GetAll of missing workspace → empty, non-nil slice, no error
	// -------------------------------------------------------------------------
	t.Run("EmptyWhenMissing", func(t *testing.T) {
		states, err := repo.GetAll(ctx, "workspace-does-not-exist")
		if err != nil {
			t.Fatalf("GetAll: want no error, got %v", err)
		}
		if len(states) != 0 {
			t.Errorf("GetAll: want empty slice, got %d states: %+v", len(states), states)
		}
	})

	// -------------------------------------------------------------------------
	// Case 2: Save → GetAll round-trip with FileList populated
	// -------------------------------------------------------------------------
	t.Run("RoundTrip_FileList", func(t *testing.T) {
		want := domainmap.ScopeState{
			WorkspaceID: "ws-roundtrip",
			LastMode:    domainmap.ExtractModeSyntax,
			FileList:    []string{"main.go", "pkg/service.go", "internal/repo/repo.go"},
		}
		if err := repo.Save(ctx, want); err != nil {
			t.Fatalf("Save: %v", err)
		}
		states, err := repo.GetAll(ctx, want.WorkspaceID)
		if err != nil {
			t.Fatalf("GetAll: %v", err)
		}
		if len(states) != 1 {
			t.Fatalf("GetAll: want 1 state, got %d", len(states))
		}
		esScopeStateEqual(t, want, states[0])
	})

	// -------------------------------------------------------------------------
	// Case 3: Save FileList=nil → file_list stored as SQL NULL → GetAll returns nil
	// -------------------------------------------------------------------------
	t.Run("NilFileList_StoresNull_ReturnsNil", func(t *testing.T) {
		state := domainmap.ScopeState{
			WorkspaceID: "ws-nil-file-list",
			LastMode:    domainmap.ExtractModeSyntax,
			FileList:    nil,
		}
		if err := repo.Save(ctx, state); err != nil {
			t.Fatalf("Save: %v", err)
		}
		states, err := repo.GetAll(ctx, state.WorkspaceID)
		if err != nil {
			t.Fatalf("GetAll: %v", err)
		}
		if len(states) != 1 {
			t.Fatalf("GetAll: want 1 state, got %d", len(states))
		}
		// Must be nil — not an empty slice.
		if states[0].FileList != nil {
			t.Errorf("FileList: want nil, got %#v (len=%d)", states[0].FileList, len(states[0].FileList))
		}
	})

	// -------------------------------------------------------------------------
	// Case 4: Upsert — two Saves → exactly 1 row, LastMode updated
	// -------------------------------------------------------------------------
	t.Run("Upsert_SingleRow_LastModeUpdated", func(t *testing.T) {
		ws := "ws-upsert"

		first := domainmap.ScopeState{
			WorkspaceID: ws,
			LastMode:    domainmap.ExtractModeSyntax,
			FileList:    []string{"a.go"},
		}
		if err := repo.Save(ctx, first); err != nil {
			t.Fatalf("Save first: %v", err)
		}

		second := domainmap.ScopeState{
			WorkspaceID: ws,
			LastMode:    domainmap.ExtractModeTypeCheck,
			FileList:    []string{"a.go", "b.go"},
		}
		if err := repo.Save(ctx, second); err != nil {
			t.Fatalf("Save second: %v", err)
		}

		// Verify exactly 1 row persisted.
		var rowCount int
		if err := pool.QueryRow(ctx,
			"SELECT COUNT(*) FROM dm_scope_state WHERE workspace_id = $1", ws,
		).Scan(&rowCount); err != nil {
			t.Fatalf("row count query: %v", err)
		}
		if rowCount != 1 {
			t.Errorf("want 1 row after 2 Saves, got %d", rowCount)
		}

		states, err := repo.GetAll(ctx, ws)
		if err != nil {
			t.Fatalf("GetAll after upsert: %v", err)
		}
		if len(states) != 1 {
			t.Fatalf("GetAll after upsert: want 1 state, got %d", len(states))
		}
		got := states[0]
		if got.LastMode != domainmap.ExtractModeTypeCheck {
			t.Errorf("LastMode: want %q, got %q", domainmap.ExtractModeTypeCheck, got.LastMode)
		}
		if len(got.FileList) != 2 {
			t.Errorf("FileList len: want 2, got %d", len(got.FileList))
		}
	})
}

// esScopeStateEqual compares two ScopeState values field by field (helper for
// the extract-state integration tests; prefixed es to avoid collision).
func esScopeStateEqual(t *testing.T, want, got domainmap.ScopeState) {
	t.Helper()
	if got.WorkspaceID != want.WorkspaceID {
		t.Errorf("WorkspaceID: want %q, got %q", want.WorkspaceID, got.WorkspaceID)
	}
	if got.LastMode != want.LastMode {
		t.Errorf("LastMode: want %q, got %q", want.LastMode, got.LastMode)
	}
	if len(got.FileList) != len(want.FileList) {
		t.Fatalf("FileList len: want %d, got %d", len(want.FileList), len(got.FileList))
	}
	for i, f := range want.FileList {
		if got.FileList[i] != f {
			t.Errorf("FileList[%d]: want %q, got %q", i, f, got.FileList[i])
		}
	}
}
