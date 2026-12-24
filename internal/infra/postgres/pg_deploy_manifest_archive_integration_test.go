//go:build integration

package postgres_test

// CD-DEPLOY-MANIFEST-RETIRE: the archive table (migration 0152) and its adapter, against a real
// database. The table has no read path by design, so the checks read it with SQL.

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const archiveWorkspace = "ws-archive-test"

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func archiveManifest(service string) deploy.Manifest {
	return deploy.Manifest{
		Service: service, Env: deploy.EnvDev, Image: "gcr.io/p/old:v1", RuntimeName: "old-backend",
		EnvVars: []deploy.EnvVar{
			{Key: "DB_PASS", Value: "db-pass:3", Secret: true},
			{Key: "LOG_LEVEL", Value: "debug"},
		},
		ServiceAccounts: []string{"sa@p.iam"},
		IAM:             []deploy.IAMBinding{{Member: "user:a@x.com", Role: "roles/viewer"}},
	}
}

func archiveCount(t *testing.T, pool *pgxpool.Pool, service string) int {
	t.Helper()
	var n int
	const q = `SELECT count(*) FROM deploy_manifest_archive WHERE workspace_id=$1 AND service=$2 AND env='dev'`
	if err := pool.QueryRow(context.Background(), q, archiveWorkspace, service).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func archiveOnce(t *testing.T, pool *pgxpool.Pool, m deploy.Manifest) string {
	t.Helper()
	id, err := postgres.NewPgManifestArchive(pool).ArchiveManifest(context.Background(),
		depapp.ArchiveRecord{WorkspaceID: archiveWorkspace, Reason: "stale since March", Actor: "sess-1", Manifest: m})
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	return id
}

// archiveChecks runs every check of the archive against pool.
func archiveChecks(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()

	t.Run("the payload equals the stored manifest and keeps the raw reference", func(t *testing.T) {
		m := archiveManifest("old-api-payload")
		if err := postgres.NewPgDeployManifestRepo(pool, archiveWorkspace).SaveManifest(ctx, m); err != nil {
			t.Fatalf("save manifest: %v", err)
		}
		id := archiveOnce(t, pool, m)
		if !uuidShape.MatchString(id) {
			t.Fatalf("id %q is not a uuid", id)
		}
		var same, raw bool
		const q = `SELECT
  (SELECT payload FROM deploy_manifests WHERE workspace_id=$1 AND service=$2 AND env='dev')
    = (SELECT payload FROM deploy_manifest_archive WHERE id=$3::uuid),
  (SELECT payload::text LIKE '%db-pass:3%' FROM deploy_manifest_archive WHERE id=$3::uuid)`
		if err := pool.QueryRow(ctx, q, archiveWorkspace, m.Service, id).Scan(&same, &raw); err != nil {
			t.Fatalf("compare payloads: %v", err)
		}
		if !same {
			t.Fatal("the archive payload differs from the stored manifest payload")
		}
		if !raw {
			t.Fatal("the archive lost the raw secret reference")
		}
	})

	t.Run("the row holds the workspace, the service, the env, the reason and the actor", func(t *testing.T) {
		id := archiveOnce(t, pool, archiveManifest("old-api-columns"))
		var ws, svc, env, reason, actor string
		var hasTime bool
		const q = `SELECT workspace_id, service, env, reason, actor, archived_at IS NOT NULL FROM deploy_manifest_archive WHERE id=$1::uuid`
		if err := pool.QueryRow(ctx, q, id).Scan(&ws, &svc, &env, &reason, &actor, &hasTime); err != nil {
			t.Fatalf("read the row: %v", err)
		}
		if ws != archiveWorkspace || svc != "old-api-columns" || env != "dev" || reason != "stale since March" || actor != "sess-1" || !hasTime {
			t.Fatalf("bad row: %q %q %q %q %q time=%v", ws, svc, env, reason, actor, hasTime)
		}
	})

	t.Run("each retire writes its own row", func(t *testing.T) {
		m := archiveManifest("old-api-twice")
		first, second := archiveOnce(t, pool, m), archiveOnce(t, pool, m)
		if first == second {
			t.Fatalf("two retires gave the same id %q", first)
		}
		if n := archiveCount(t, pool, m.Service); n != 2 {
			t.Fatalf("rows = %d, want 2", n)
		}
	})

	t.Run("a refused record writes no row", func(t *testing.T) {
		m := archiveManifest("old-api-refused")
		_, err := postgres.NewPgManifestArchive(pool).ArchiveManifest(ctx, depapp.ArchiveRecord{Reason: "stale", Manifest: m})
		if !errors.Is(err, postgres.ErrArchiveRecordInvalid) {
			t.Fatalf("want ErrArchiveRecordInvalid, got %v", err)
		}
		if n := archiveCount(t, pool, m.Service); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})

	t.Run("a row that the table refuses gives an error, no id and no row", func(t *testing.T) {
		m := archiveManifest("old-api-insert-fails")
		// An empty reason breaks the CHECK of the table, so the insert fails.
		id, err := postgres.NewPgManifestArchive(pool).ArchiveManifest(ctx,
			depapp.ArchiveRecord{WorkspaceID: archiveWorkspace, Reason: "", Manifest: m})
		if err == nil || !strings.Contains(err.Error(), "insert") {
			t.Fatalf("want an insert error, got %v", err)
		}
		if id != "" {
			t.Fatalf("a failed insert must give no id, got %q", id)
		}
		if n := archiveCount(t, pool, m.Service); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})

	t.Run("a row cannot be updated or deleted", func(t *testing.T) {
		m := archiveManifest("old-api-immutable")
		id := archiveOnce(t, pool, m)
		for _, stmt := range []string{
			`UPDATE deploy_manifest_archive SET reason='changed' WHERE id=$1::uuid`,
			`UPDATE deploy_manifest_archive SET payload='{}'::jsonb WHERE id=$1::uuid`,
			`DELETE FROM deploy_manifest_archive WHERE id=$1::uuid`,
		} {
			_, err := pool.Exec(ctx, stmt, id)
			if err == nil || !strings.Contains(err.Error(), "immutable") {
				t.Fatalf("%q: want an immutable error, got %v", stmt, err)
			}
		}
		if n := archiveCount(t, pool, m.Service); n != 1 {
			t.Fatalf("rows = %d, want 1", n)
		}
	})

	t.Run("the table refuses an empty reason and a reason over 500 characters", func(t *testing.T) {
		const q = `INSERT INTO deploy_manifest_archive (workspace_id, service, env, payload, reason) VALUES ($1,'old-api-reason','dev','{}'::jsonb,$2)`
		for _, reason := range []string{"", strings.Repeat("a", 501)} {
			if _, err := pool.Exec(ctx, q, archiveWorkspace, reason); err == nil {
				t.Fatalf("a reason of %d characters was accepted", len(reason))
			}
		}
		if _, err := pool.Exec(ctx, q, archiveWorkspace, strings.Repeat("a", 500)); err != nil {
			t.Fatalf("a reason of 500 characters must pass: %v", err)
		}
	})
}

func TestPgManifestArchive(t *testing.T) {
	archiveChecks(t, kbBoot(t))
}
