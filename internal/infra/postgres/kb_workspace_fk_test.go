//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// isFKViolation returns true when err carries SQLSTATE 23503 (foreign_key_violation).
// Still used by kb_cards_composite_pk_integration_test.go.
func isFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// kbBootRaw spins up a container and returns both the DSN and an unmigrated pool.
// The caller is responsible for running migrations.
func kbBootRaw(t *testing.T) (pool *pgxpool.Pool, dsn string) {
	t.Helper()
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

	dsn, err = ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err = postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, dsn
}

// --- Epic FK tests ---

// TestWorkspaceFKAllowsXWorkspaceEpic: epic_id is a SOFT reference (no FK) as
// of migration 0065 (EP-074/CD-739) — it deliberately DROPS
// kb_cards_epic_id_fkey to preserve cross-workspace epic assignment (the
// behavior migration 0060/CD-734 introduced): an orchestrator manages epics
// centrally while cards live in per-project workspaces. A composite PK
// (id, workspace_id) alone resolves the cross-workspace ID-collision problem
// that motivated 0058's now-superseded composite FK; re-imposing FK
// enforcement here would silently break that cross-workspace assignment
// feature. This test previously asserted the OLD (0058-era) composite-FK
// behavior and failed against current migrations — rewritten to assert the
// current, intentional contract instead of the one 0060/0065 replaced.
func TestWorkspaceFKAllowsXWorkspaceEpic(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	wsA := fmt.Sprintf("ws-fk-rej-epic-a-%d", ts)
	wsB := fmt.Sprintf("ws-fk-rej-epic-b-%d", ts)
	epicID := fmt.Sprintf("EP-FK-REJ-%d", ts)
	cardID := fmt.Sprintf("CD-FK-REJ-EPIC-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_epics (id, workspace_id, title, description, status, priority, created_at)
		 VALUES ($1, $2, 'Epic A', '', 'backlog', 'medium', $3)`,
		epicID, wsA, now)
	if err != nil {
		t.Fatalf("insert epic ws-A: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, epic_id, created_at)
		 VALUES ($1, $2, 'Card B', '', 'backlog', 'medium', $3, $4)`,
		cardID, wsB, epicID, now)
	if err != nil {
		t.Fatalf("cross-workspace epic_id must be allowed (soft reference, migration 0065): %v", err)
	}
	t.Logf("correctly allowed cross-workspace epic reference (soft ref, 0065)")
}

// TestWorkspaceFKAllowsSameWorkspaceEpic: happy path — same-workspace epic accepted.
func TestWorkspaceFKAllowsSameWorkspaceEpic(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	ws := fmt.Sprintf("ws-fk-same-epic-%d", ts)
	epicID := fmt.Sprintf("EP-FK-SAME-%d", ts)
	cardID := fmt.Sprintf("CD-FK-SAME-EPIC-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_epics (id, workspace_id, title, description, status, priority, created_at)
		 VALUES ($1, $2, 'Epic same', '', 'backlog', 'medium', $3)`,
		epicID, ws, now)
	if err != nil {
		t.Fatalf("insert epic: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, epic_id, created_at)
		 VALUES ($1, $2, 'Card same', '', 'backlog', 'medium', $3, $4)`,
		cardID, ws, epicID, now)
	if err != nil {
		t.Fatalf("same-workspace epic insert should succeed: %v", err)
	}
}

// TestWorkspaceFKEpicIDSurvivesEpicDelete: epic_id has no FK (migration 0065
// dropped kb_cards_epic_id_fkey along with the ON DELETE SET NULL cascade it
// carried) — it is a soft reference, same family as roadmap/side_tasks/
// card_tasks. Deleting the epic leaves the card's epic_id as a dangling
// reference rather than nulling it; workspace_id (unrelated column) must
// still survive unchanged. Previously asserted the pre-0065 SET NULL
// cascade, which no longer exists.
func TestWorkspaceFKEpicIDSurvivesEpicDelete(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	ws := fmt.Sprintf("ws-fk-del-epic-%d", ts)
	epicID := fmt.Sprintf("EP-FK-DEL-%d", ts)
	cardID := fmt.Sprintf("CD-FK-DEL-EPIC-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_epics (id, workspace_id, title, description, status, priority, created_at)
		 VALUES ($1, $2, 'Epic del', '', 'backlog', 'medium', $3)`,
		epicID, ws, now)
	if err != nil {
		t.Fatalf("insert epic: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, epic_id, created_at)
		 VALUES ($1, $2, 'Card del', '', 'backlog', 'medium', $3, $4)`,
		cardID, ws, epicID, now)
	if err != nil {
		t.Fatalf("insert card: %v", err)
	}

	if _, err = pool.Exec(ctx, `DELETE FROM kb_epics WHERE id = $1`, epicID); err != nil {
		t.Fatalf("delete epic: %v", err)
	}

	var wsID, gotEpicID *string
	if err = pool.QueryRow(ctx,
		`SELECT workspace_id, epic_id FROM kb_cards WHERE id = $1`, cardID).
		Scan(&wsID, &gotEpicID); err != nil {
		t.Fatalf("query card: %v", err)
	}
	if wsID == nil || *wsID != ws {
		t.Errorf("workspace_id corrupted after epic delete: got %v, want %q", wsID, ws)
	}
	if gotEpicID == nil || *gotEpicID != epicID {
		t.Errorf("epic_id should survive as a dangling soft reference after epic delete (no FK since migration 0065), got %v, want %q", gotEpicID, epicID)
	}
}

// --- Sprint FK tests (mirrors of the epic tests, covers AC2) ---

// TestWorkspaceFKAllowsXWorkspaceSprint: sprint_id is a SOFT reference (no FK)
// as of migration 0066 (EP-074/CD-740), mirroring epic_id/0065 — see
// TestWorkspaceFKAllowsXWorkspaceEpic's comment for the full rationale.
func TestWorkspaceFKAllowsXWorkspaceSprint(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	wsA := fmt.Sprintf("ws-fk-rej-spr-a-%d", ts)
	wsB := fmt.Sprintf("ws-fk-rej-spr-b-%d", ts)
	sprintID := fmt.Sprintf("SP-FK-REJ-%d", ts)
	cardID := fmt.Sprintf("CD-FK-REJ-SPR-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_sprints (id, workspace_id, name, goal, status, created_at)
		 VALUES ($1, $2, 'Sprint A', '', 'planning', $3)`,
		sprintID, wsA, now)
	if err != nil {
		t.Fatalf("insert sprint ws-A: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, sprint_id, created_at)
		 VALUES ($1, $2, 'Card B', '', 'backlog', 'medium', $3, $4)`,
		cardID, wsB, sprintID, now)
	if err != nil {
		t.Fatalf("cross-workspace sprint_id must be allowed (soft reference, migration 0066): %v", err)
	}
	t.Logf("correctly allowed cross-workspace sprint reference (soft ref, 0066)")
}

// TestWorkspaceFKAllowsSameWorkspaceSprint: happy path — same-workspace sprint accepted.
func TestWorkspaceFKAllowsSameWorkspaceSprint(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	ws := fmt.Sprintf("ws-fk-same-spr-%d", ts)
	sprintID := fmt.Sprintf("SP-FK-SAME-%d", ts)
	cardID := fmt.Sprintf("CD-FK-SAME-SPR-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_sprints (id, workspace_id, name, goal, status, created_at)
		 VALUES ($1, $2, 'Sprint same', '', 'planning', $3)`,
		sprintID, ws, now)
	if err != nil {
		t.Fatalf("insert sprint: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, sprint_id, created_at)
		 VALUES ($1, $2, 'Card same', '', 'backlog', 'medium', $3, $4)`,
		cardID, ws, sprintID, now)
	if err != nil {
		t.Fatalf("same-workspace sprint insert should succeed: %v", err)
	}
}

// TestWorkspaceFKSprintIDSurvivesSprintDelete: sprint_id has no FK (migration
// 0066 dropped kb_cards_sprint_id_fkey along with its ON DELETE SET NULL
// cascade) — mirrors TestWorkspaceFKEpicIDSurvivesEpicDelete for sprint.
func TestWorkspaceFKSprintIDSurvivesSprintDelete(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	ws := fmt.Sprintf("ws-fk-del-spr-%d", ts)
	sprintID := fmt.Sprintf("SP-FK-DEL-%d", ts)
	cardID := fmt.Sprintf("CD-FK-DEL-SPR-%d", ts)

	_, err := pool.Exec(ctx,
		`INSERT INTO kb_sprints (id, workspace_id, name, goal, status, created_at)
		 VALUES ($1, $2, 'Sprint del', '', 'planning', $3)`,
		sprintID, ws, now)
	if err != nil {
		t.Fatalf("insert sprint: %v", err)
	}

	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, sprint_id, created_at)
		 VALUES ($1, $2, 'Card del', '', 'backlog', 'medium', $3, $4)`,
		cardID, ws, sprintID, now)
	if err != nil {
		t.Fatalf("insert card: %v", err)
	}

	if _, err = pool.Exec(ctx, `DELETE FROM kb_sprints WHERE id = $1`, sprintID); err != nil {
		t.Fatalf("delete sprint: %v", err)
	}

	var wsID, gotSprintID *string
	if err = pool.QueryRow(ctx,
		`SELECT workspace_id, sprint_id FROM kb_cards WHERE id = $1`, cardID).
		Scan(&wsID, &gotSprintID); err != nil {
		t.Fatalf("query card: %v", err)
	}
	if wsID == nil || *wsID != ws {
		t.Errorf("workspace_id corrupted after sprint delete: got %v, want %q", wsID, ws)
	}
	if gotSprintID == nil || *gotSprintID != sprintID {
		t.Errorf("sprint_id should survive as a dangling soft reference after sprint delete (no FK since migration 0066), got %v, want %q", gotSprintID, sprintID)
	}
}

// --- Orphan pre-check test ---

// TestWorkspaceFKOrphanPrecheck verifies the data_integrity=medium risk path in
// the up migration: existing cross-workspace epic/sprint references are nullified
// by the UPDATE...WHERE NOT EXISTS blocks BEFORE the composite FK is added.
//
// Sequence: apply migrations 0001-0057 (old single-column FK schema) → seed an
// orphan card whose epic_id points to a different workspace → apply migration 0058
// → assert epic_id is NULL and workspace_id is intact.
func TestWorkspaceFKOrphanPrecheck(t *testing.T) {
	pool, dsn := kbBootRaw(t)
	ctx := context.Background()

	// Apply migrations up to 0057 (old schema: single-column FK on epic_id).
	if err := postgres.RunMigrationsToVersion(dsn, 57); err != nil {
		t.Fatalf("RunMigrationsToVersion(57): %v", err)
	}

	ts := time.Now().UnixNano()
	now := time.Now().UTC()

	wsA := fmt.Sprintf("ws-orphan-a-%d", ts)
	wsB := fmt.Sprintf("ws-orphan-b-%d", ts)
	epicID := fmt.Sprintf("EP-ORPHAN-%d", ts)
	cardID := fmt.Sprintf("CD-ORPHAN-%d", ts)

	// Insert epic in wsA.
	_, err := pool.Exec(ctx,
		`INSERT INTO kb_epics (id, workspace_id, title, description, status, priority, created_at)
		 VALUES ($1, $2, 'Orphan Epic', '', 'backlog', 'medium', $3)`,
		epicID, wsA, now)
	if err != nil {
		t.Fatalf("insert orphan epic: %v", err)
	}

	// Insert card in wsB referencing the epic from wsA — valid under the old FK
	// (it only checks epic_id exists in kb_epics, not workspace isolation).
	_, err = pool.Exec(ctx,
		`INSERT INTO kb_cards (id, workspace_id, title, description, status, priority, epic_id, created_at)
		 VALUES ($1, $2, 'Orphan Card', '', 'backlog', 'medium', $3, $4)`,
		cardID, wsB, epicID, now)
	if err != nil {
		t.Fatalf("insert orphan card (should succeed under old schema): %v", err)
	}

	// Apply migration 0058: pre-check UPDATE nullifies the cross-workspace epic_id.
	if err := postgres.RunMigrationsToVersion(dsn, 58); err != nil {
		t.Fatalf("RunMigrationsToVersion(58): %v", err)
	}

	var wsID, gotEpicID *string
	if err = pool.QueryRow(ctx,
		`SELECT workspace_id, epic_id FROM kb_cards WHERE id = $1`, cardID).
		Scan(&wsID, &gotEpicID); err != nil {
		t.Fatalf("query orphan card after 0058: %v", err)
	}
	if wsID == nil || *wsID != wsB {
		t.Errorf("workspace_id corrupted by orphan pre-check: got %v, want %q", wsID, wsB)
	}
	if gotEpicID != nil {
		t.Errorf("cross-workspace epic_id should have been nullified by pre-check, got %q", *gotEpicID)
	}
	t.Log("orphan pre-check: cross-workspace epic_id nullified, workspace_id preserved")
}
