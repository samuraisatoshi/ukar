//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/app/icg/icgcompat"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// Env vars of the ICG compatibility differential (CD-ICG-COMPAT-DIFFERENTIAL).
const (
	icgCompatSourceEnv  = "UKAR_ICG_COMPAT_SOURCE_DSN"
	icgCompatOutEnv     = "UKAR_ICG_COMPAT_OUT"
	icgCompatBaseRevEnv = "UKAR_ICG_COMPAT_BASE_REV"
	icgCompatUpdateEnv  = "UKAR_ICG_COMPAT_UPDATE_GOLDEN"
)

// icgCompatTables are the ICG tables that the frozen outputs read, in foreign key order.
var icgCompatTables = []string{
	"icg_env_workspace", "icg_entity_types", "icg_relation_types", "icg_policies",
	"icg_templates", "icg_entities", "icg_edges", "icg_gates",
}

// icgCompatBootCopy makes a throwaway database that holds a copy of the ICG tables of sourceDSN.
// It migrates to the source schema version, loads the copy, and then migrates to the head of this revision.
// The source is read in one REPEATABLE READ, READ ONLY transaction.
func icgCompatBootCopy(t *testing.T, baseDSN, sourceDSN string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	src, tx := icgCompatSourceTx(t, ctx, sourceDSN)
	defer func() { _ = tx.Rollback(ctx); _ = src.Close(ctx) }()

	var srcVersion int64
	var dirty bool
	if err := tx.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&srcVersion, &dirty); err != nil {
		t.Fatalf("%s: read source schema version: %v", icgCompatSourceEnv, err)
	}
	if dirty {
		t.Fatalf("%s: source schema version %d is dirty", icgCompatSourceEnv, srcVersion)
	}
	head := icgCompatHeadVersion(t)
	target := uint(min(srcVersion, head))

	dsn := localDBCreate(t, baseDSN)
	if err := postgres.RunMigrationsToVersion(dsn, target); err != nil {
		t.Fatalf("migrate copy to %d: %v", target, err)
	}
	pool := localDBPool(t, dsn)
	icgCompatLoad(t, ctx, tx, pool)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("migrate copy to head %d: %v", head, err)
	}
	t.Logf("icg copy: source version %d, loaded at %d, migrated to head %d", srcVersion, target, head)
	return pool
}

func icgCompatSourceTx(t *testing.T, ctx context.Context, sourceDSN string) (*pgx.Conn, pgx.Tx) {
	t.Helper()
	cfg, err := pgx.ParseConfig(sourceDSN)
	if err != nil {
		t.Fatalf("%s: parse dsn: %v", icgCompatSourceEnv, err)
	}
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("%s: connect: %v", icgCompatSourceEnv, err)
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("%s: begin read-only transaction: %v", icgCompatSourceEnv, err)
	}
	return conn, tx
}

// icgCompatHeadVersion reads the highest up migration of this revision from the migrations folder.
func icgCompatHeadVersion(t *testing.T) int64 {
	t.Helper()
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations folder: %v", err)
	}
	var head int64
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		prefix, _, _ := strings.Cut(name, "_")
		v, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			t.Fatalf("migration %s: bad version prefix: %v", name, err)
		}
		head = max(head, v)
	}
	if head == 0 {
		t.Fatal("no up migration found")
	}
	return head
}

// icgCompatLoad replaces the migration seeds of the copy with the source rows, table by table.
// It copies only the columns that both schemas have.
func icgCompatLoad(t *testing.T, ctx context.Context, src pgx.Tx, dst *pgxpool.Pool) {
	t.Helper()
	conn, err := dst.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire copy connection: %v", err)
	}
	defer conn.Release()
	dtx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin copy transaction: %v", err)
	}
	defer func() { _ = dtx.Rollback(ctx) }()
	if _, err := dtx.Exec(ctx, `TRUNCATE `+strings.Join(icgCompatTables, ", ")+` CASCADE`); err != nil {
		t.Fatalf("truncate copy tables: %v", err)
	}
	for _, table := range icgCompatTables {
		cols := icgCompatCommonColumns(t, ctx, src, dtx, table)
		n, err := icgCompatCopyTable(ctx, src, dtx, table, cols)
		if err != nil {
			t.Fatalf("copy %s: %v", table, err)
		}
		t.Logf("icg copy: %s %d rows", table, n)
	}
	if err := dtx.Commit(ctx); err != nil {
		t.Fatalf("commit copy: %v", err)
	}
}

func icgCompatCommonColumns(t *testing.T, ctx context.Context, src, dst pgx.Tx, table string) []string {
	t.Helper()
	srcCols := icgCompatColumns(t, ctx, src, table)
	dstSet := map[string]bool{}
	for _, c := range icgCompatColumns(t, ctx, dst, table) {
		dstSet[c] = true
	}
	var common []string
	for _, c := range srcCols {
		if dstSet[c] {
			common = append(common, c)
		}
	}
	if len(common) == 0 {
		t.Fatalf("copy %s: no common column", table)
	}
	return common
}

func icgCompatColumns(t *testing.T, ctx context.Context, q pgx.Tx, table string) []string {
	t.Helper()
	rows, err := q.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'NEVER' ORDER BY ordinal_position`, table)
	if err != nil {
		t.Fatalf("columns of %s: %v", table, err)
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("columns of %s: %v", table, err)
	}
	return cols
}

func icgCompatCopyTable(ctx context.Context, src, dst pgx.Tx, table string, cols []string) (int64, error) {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = pgx.Identifier{c}.Sanitize()
	}
	list := strings.Join(quoted, ", ")
	pr, pw := io.Pipe()
	srcErr := make(chan error, 1)
	go func() {
		_, err := src.Conn().PgConn().CopyTo(ctx, pw, `COPY (SELECT `+list+` FROM `+table+`) TO STDOUT`)
		_ = pw.CloseWithError(err)
		srcErr <- err
	}()
	tag, err := dst.Conn().PgConn().CopyFrom(ctx, pr, `COPY `+table+` (`+list+`) FROM STDIN`)
	_ = pr.CloseWithError(err)
	if sErr := <-srcErr; sErr != nil {
		return 0, fmt.Errorf("read source: %w", sErr)
	}
	if err != nil {
		return 0, fmt.Errorf("write copy: %w", err)
	}
	return tag.RowsAffected(), nil
}

// icgCompatTargets lists every workspace and env pair of the database, in sorted order.
func icgCompatTargets(t *testing.T, pool *pgxpool.Pool) []icgcompat.Target {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT workspace_id, env FROM icg_entities
		UNION SELECT workspace_id, env FROM icg_env_workspace
		UNION SELECT workspace_id, env FROM icg_gates
		ORDER BY 1, 2`)
	if err != nil {
		t.Fatalf("list targets: %v", err)
	}
	targets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (icgcompat.Target, error) {
		var tg icgcompat.Target
		err := r.Scan(&tg.WorkspaceID, &tg.Env)
		return tg, err
	})
	if err != nil {
		t.Fatalf("list targets: %v", err)
	}
	return targets
}

// icgCompatCapture runs the frozen call order on pool, in a scratch working directory.
func icgCompatCapture(t *testing.T, pool *pgxpool.Pool) []byte {
	t.Helper()
	targets := icgCompatTargets(t, pool)
	t.Chdir(t.TempDir())
	store := postgres.NewPgICGStore(pool)
	svc := icgapp.NewService(store, postgres.NewPgICGPolicyStore(pool))
	plans := icgapp.NewICGExecutionPlanService(store, svc, svc)
	out, err := icgcompat.Capture(context.Background(), svc, plans, targets)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	t.Logf("icg capture: %d targets, %d bytes", len(targets), len(out))
	return out
}

// icgCompatRepoRoot is the repository root of this package folder.
func icgCompatRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	return root
}

// icgCompatOutsideRepo refuses an output path in the repository: real project data never goes into the repo.
func icgCompatOutsideRepo(t *testing.T, root, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("%s: %v", icgCompatOutEnv, err)
	}
	rel, err := filepath.Rel(root, abs)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("%s=%s is in the repository; use a scratch folder outside it", icgCompatOutEnv, abs)
	}
	return abs
}
