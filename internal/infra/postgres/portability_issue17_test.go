package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func indexOfTable(tables []dom.TableEntry, name string) int {
	for i, t := range tables {
		if t.Name == name {
			return i
		}
	}
	return -1
}

func swapDBName(rawDSN, dbName string) (string, error) {
	u, err := url.Parse(rawDSN)
	if err != nil {
		return "", err
	}
	u.Path = "/" + dbName
	return u.String(), nil
}

func createTempMigratedDB(t *testing.T, adminPool *pgxpool.Pool, baseDSN, dbName string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ident := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Skipf("cannot create temp DB %s (need CREATEDB privilege): %v", dbName, err)
	}
	t.Cleanup(func() {
		dctx, dcancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer dcancel()
		_, _ = adminPool.Exec(dctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
	})
	dsn, err := swapDBName(baseDSN, dbName)
	if err != nil {
		t.Fatalf("swapDBName: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations(%s): %v", dbName, err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New(%s): %v", dbName, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func writeNDJSONFixture(t *testing.T, dir, name string, rows []map[string]any, catalog bool) dom.TableEntry {
	t.Helper()
	var buf strings.Builder
	for _, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal %s row: %v", name, err)
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	data := []byte(buf.String())
	if err := os.MkdirAll(filepath.Join(dir, "tables"), 0o755); err != nil {
		t.Fatal(err)
	}
	rel := "tables/" + name + ".ndjson"
	if err := os.WriteFile(filepath.Join(dir, rel), data, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return dom.TableEntry{
		Name:     name,
		RelPath:  rel,
		RowCount: int64(len(rows)),
		Bytes:    int64(len(data)),
		SHA256:   hex.EncodeToString(sum[:]),
		Catalog:  catalog,
	}
}

func TestPortabilityImportIssue17FreshDB(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Postgres Issue #17 regression test in -short mode")
	}
	baseDSN := strings.TrimSpace(os.Getenv("UKAR_PG_DSN"))
	if baseDSN == "" {
		baseDSN = "postgres://ukar@localhost:5432/ukar?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adminPool, err := pgxpool.New(ctx, baseDSN)
	if err != nil {
		t.Skipf("pgxpool connect failed: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Ping(ctx); err != nil {
		t.Skipf("postgres unreachable: %v", err)
	}

	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	srcPool := createTempMigratedDB(t, adminPool, baseDSN, "ukar_i17_src_"+stamp)
	dstPool := createTempMigratedDB(t, adminPool, baseDSN, "ukar_i17_dst_"+stamp)

	srcID := "wsp-i17-src-" + stamp
	dstID := "wsp-i17-dst-" + stamp
	legID := "wsp-i17-leg-" + stamp
	errID := "wsp-i17-err-" + stamp
	legacyTypeID := "legacy_issue17_type_" + stamp
	envCfgID := "envcfg-i17-" + stamp
	snapHash := "snaphash-i17-" + stamp
	embID := "emb-i17-" + stamp
	taskID := "tsk-i17-" + stamp
	cardID := "CD-I17-" + stamp
	parentEntID := "ent-parent-i17-" + stamp
	childEntID := "ent-child-i17-" + stamp
	now := time.Now().UTC()

	mustSrc := func(q string, args ...any) {
		t.Helper()
		if _, err := srcPool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("src exec %q: %v", q, err)
		}
	}

	// Seed source DB with all 5 Issue #17 failure modes.
	mustSrc(`INSERT INTO workspaces (id, name, directory, status, vault_rel, created_at, updated_at) VALUES ($1,$2,$3,'active','.ukar/vault',$4,$4)`,
		srcID, "Issue17 Source", t.TempDir(), now)
	mustSrc(`INSERT INTO embeddings (id, embedding, workspace_id) VALUES ($1, array_fill(0.01::real, ARRAY[768])::vector, $2)`, embID, srcID)
	mustSrc(`INSERT INTO dm_entities (workspace_id, fqn, kind, embedding_id) VALUES ($1, 'pkg.Foo', 'struct', $2)`, srcID, embID)
	mustSrc(`INSERT INTO card_tasks (id, card_id, workspace_id) VALUES ($1, $2, $3)`, taskID, cardID, srcID)
	mustSrc(`INSERT INTO card_task_contracts (task_id, card_id, card_summary, unit_type, unit_name, workspace_id) VALUES ($1,$2,'summary','fn','Foo',$3)`,
		taskID, cardID, srcID)
	mustSrc(`INSERT INTO env_configs (id, workspace_id, name, status, created_at, updated_at) VALUES ($1,$2,'default','active',$3,$3)`, envCfgID, srcID, now)
	mustSrc(`INSERT INTO env_snapshots (hash, env_config_id, entries, created_at) VALUES ($1,$2,'[]'::jsonb,$3)`, snapHash, envCfgID, now)
	mustSrc(`UPDATE env_configs SET baseline_hash = $1 WHERE id = $2`, snapHash, envCfgID)
	mustSrc(`INSERT INTO icg_entity_types (id, label) VALUES ($1, 'Legacy Issue17 Type')`, legacyTypeID)
	mustSrc(`INSERT INTO icg_entities (id, type_id, env, name, workspace_id, created_at, updated_at) VALUES ($1,$2,'prod','parent',$3,$4,$4)`,
		parentEntID, legacyTypeID, srcID, now)
	mustSrc(`INSERT INTO icg_entities (id, type_id, env, name, parent_id, workspace_id, created_at, updated_at) VALUES ($1,$2,'prod','child',$3,$4,$5,$5)`,
		childEntID, legacyTypeID, parentEntID, srcID, now)

	srcStore := postgres.NewPgPortabilityStore(srcPool)
	dstStore := postgres.NewPgPortabilityStore(dstPool)

	exportDir := filepath.Join(t.TempDir(), "tables")
	expRes, err := srcStore.ExportWorkspaceTables(ctx, dom.ExportTablesRequest{
		WorkspaceID:       srcID,
		TablesDir:         exportDir,
		IncludeEmbeddings: false,
	})
	if err != nil {
		t.Fatalf("ExportWorkspaceTables: %v", err)
	}

	// Fix 4a: env_configs precedes env_snapshots in exported manifest.
	cfgIdx := indexOfTable(expRes.Tables, "env_configs")
	snapIdx := indexOfTable(expRes.Tables, "env_snapshots")
	if cfgIdx < 0 || snapIdx < 0 || cfgIdx >= snapIdx {
		t.Fatalf("expected env_configs (%d) before env_snapshots (%d)", cfgIdx, snapIdx)
	}
	// Fix 5: icg_entity_types exported as catalog table before icg_entities.
	catIdx := indexOfTable(expRes.Tables, "icg_entity_types")
	entIdx := indexOfTable(expRes.Tables, "icg_entities")
	if catIdx < 0 || !expRes.Tables[catIdx].Catalog || catIdx >= entIdx {
		t.Fatalf("expected catalog icg_entity_types (%d) before icg_entities (%d)", catIdx, entIdx)
	}
	// Fix 2: exported dm_entities NDJSON nulled embedding_id when include_embeddings=false.
	dmRaw, err := os.ReadFile(filepath.Join(exportDir, "dm_entities.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var dmRow map[string]any
	if err := json.Unmarshal(dmRaw, &dmRow); err != nil {
		t.Fatal(err)
	}
	if dmRow["embedding_id"] != nil {
		t.Fatalf("expected exported dm_entities.embedding_id to be null, got %#v", dmRow["embedding_id"])
	}

	// Import into the genuinely fresh dstDB (which lacks legacyTypeID and embID).
	impRes, err := dstStore.ImportWorkspaceTx(ctx, dom.ImportTxRequest{
		MountPoint: filepath.Dir(exportDir),
		Manifest: dom.BundleManifest{
			Magic:             dom.BundleMagic,
			BundleVersion:     dom.BundleVersion,
			SchemaVersion:     expRes.SchemaVersion,
			SourceWorkspaceID: srcID,
			Tables:            expRes.Tables,
		},
		EffectiveWorkspaceID: dstID,
		TargetDir:            t.TempDir(),
	})
	if err != nil {
		t.Fatalf("ImportWorkspaceTx fresh DB: %v", err)
	}
	if impRes.TablesImported < 6 {
		t.Fatalf("unexpected TablesImported=%d", impRes.TablesImported)
	}

	// Verify Fix 5 restored legacy catalog type and Fix 4b preserved child->parent link.
	var gotParent *string
	if err := dstPool.QueryRow(ctx, `SELECT parent_id FROM icg_entities WHERE workspace_id=$1 AND id=$2`, dstID, childEntID).Scan(&gotParent); err != nil {
		t.Fatalf("query imported child icg_entity: %v", err)
	}
	if gotParent == nil || *gotParent != parentEntID {
		t.Fatalf("child parent_id = %v, want %q", gotParent, parentEntID)
	}

	// Verify Fix 3 sequence sync: inserting a new env_snapshots row succeeds without collision.
	var maxSeq, newSeq int64
	if err := dstPool.QueryRow(ctx, `SELECT MAX(seq) FROM env_snapshots`).Scan(&maxSeq); err != nil {
		t.Fatal(err)
	}
	if err := dstPool.QueryRow(ctx, `INSERT INTO env_snapshots (hash, env_config_id, entries, created_at) VALUES ($1,$2,'[]'::jsonb,$3) RETURNING seq`,
		"snaphash-after-"+stamp, envCfgID, now).Scan(&newSeq); err != nil {
		t.Fatalf("insert post-import env_snapshots failed: %v", err)
	}
	if newSeq <= maxSeq {
		t.Fatalf("expected newSeq > %d, got %d", maxSeq, newSeq)
	}

	// Simulate importing a legacy v1.19.1 archive with all flaws present:
	// (1) explicit null in allowed_tools, (2) dangling embedding_id,
	// (3) env_snapshots BEFORE env_configs + explicit seq, (4) child icg_entities BEFORE parent.
	legDir := t.TempDir()
	legTaskID := "tsk-leg-" + stamp
	legEnvID := "envcfg-leg-" + stamp
	legSnapHash := "snaphash-leg-" + stamp
	legParentID := "ent-leg-p-" + stamp
	legChildID := "ent-leg-c-" + stamp
	legTables := []dom.TableEntry{
		writeNDJSONFixture(t, legDir, "env_snapshots", []map[string]any{
			{"hash": legSnapHash, "env_config_id": legEnvID, "seq": maxSeq + 50, "hash_algorithm": "sha256-sorted-kv-v1", "entries": []any{}, "created_at": now},
		}, false),
		writeNDJSONFixture(t, legDir, "workspaces", []map[string]any{
			{"id": legID, "name": "Legacy", "directory": "/old/path", "status": "active", "vault_rel": ".ukar/vault", "created_at": now, "updated_at": now},
		}, false),
		writeNDJSONFixture(t, legDir, "env_configs", []map[string]any{
			{"id": legEnvID, "workspace_id": legID, "name": "default", "status": "active", "baseline_hash": legSnapHash, "created_at": now, "updated_at": now},
		}, false),
		writeNDJSONFixture(t, legDir, "dm_entities", []map[string]any{
			{"workspace_id": legID, "fqn": "pkg.Bar", "kind": "func", "embedding_id": "missing-emb-id"},
		}, false),
		writeNDJSONFixture(t, legDir, "card_tasks", []map[string]any{
			{"id": legTaskID, "card_id": cardID, "workspace_id": legID},
		}, false),
		writeNDJSONFixture(t, legDir, "card_task_contracts", []map[string]any{
			{"task_id": legTaskID, "card_id": cardID, "card_summary": "s", "unit_type": "fn", "unit_name": "Bar", "workspace_id": legID, "allowed_tools": nil, "targets_capability": nil},
		}, false),
		writeNDJSONFixture(t, legDir, "icg_entities", []map[string]any{
			{"id": legChildID, "type_id": legacyTypeID, "env": "prod", "name": "child", "parent_id": legParentID, "workspace_id": legID, "created_at": now, "updated_at": now},
			{"id": legParentID, "type_id": legacyTypeID, "env": "prod", "name": "parent", "parent_id": nil, "workspace_id": legID, "created_at": now, "updated_at": now},
		}, false),
	}
	if _, err := dstStore.ImportWorkspaceTx(ctx, dom.ImportTxRequest{
		MountPoint: legDir,
		Manifest: dom.BundleManifest{
			Magic:             dom.BundleMagic,
			BundleVersion:     dom.BundleVersion,
			SchemaVersion:     expRes.SchemaVersion,
			SourceWorkspaceID: legID,
			Tables:            legTables,
		},
		EffectiveWorkspaceID: legID,
		TargetDir:            t.TempDir(),
	}); err != nil {
		t.Fatalf("ImportWorkspaceTx legacy v1.19.1 archive failed: %v", err)
	}
	var allowedTools string
	if err := dstPool.QueryRow(ctx, `SELECT allowed_tools::text FROM card_task_contracts WHERE task_id=$1`, legTaskID).Scan(&allowedTools); err != nil {
		t.Fatal(err)
	}
	if allowedTools != "[]" {
		t.Fatalf("allowed_tools = %q, want []", allowedTools)
	}
	var legEmb *string
	if err := dstPool.QueryRow(ctx, `SELECT embedding_id FROM dm_entities WHERE workspace_id=$1 AND fqn='pkg.Bar'`, legID).Scan(&legEmb); err != nil {
		t.Fatal(err)
	}
	if legEmb != nil {
		t.Fatalf("expected dangling embedding_id nulled, got %q", *legEmb)
	}
	var legParent *string
	if err := dstPool.QueryRow(ctx, `SELECT parent_id FROM icg_entities WHERE workspace_id=$1 AND id=$2`, legID, legChildID).Scan(&legParent); err != nil {
		t.Fatal(err)
	}
	if legParent == nil || *legParent != legParentID {
		t.Fatalf("legacy child parent_id = %v, want %q", legParent, legParentID)
	}

	// Verify Fix 6: structural error returns ErrImportLoadFailed with table/row/sqlstate/constraint.
	errDir := t.TempDir()
	errTables := []dom.TableEntry{
		writeNDJSONFixture(t, errDir, "workspaces", []map[string]any{
			{"id": errID, "name": "Err", "directory": "/err", "status": "active", "created_at": now, "updated_at": now},
		}, false),
		writeNDJSONFixture(t, errDir, "card_task_contracts", []map[string]any{
			{"task_id": "missing-task-" + stamp, "card_id": cardID, "card_summary": "s", "unit_type": "fn", "unit_name": "X", "workspace_id": errID},
		}, false),
	}
	_, err = dstStore.ImportWorkspaceTx(ctx, dom.ImportTxRequest{
		MountPoint: errDir,
		Manifest: dom.BundleManifest{
			Magic:             dom.BundleMagic,
			BundleVersion:     dom.BundleVersion,
			SchemaVersion:     expRes.SchemaVersion,
			SourceWorkspaceID: errID,
			Tables:            errTables,
		},
		EffectiveWorkspaceID: errID,
		TargetDir:            t.TempDir(),
	})
	if !errors.Is(err, dom.ErrImportLoadFailed) {
		t.Fatalf("expected ErrImportLoadFailed, got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"table=card_task_contracts", "row=1", "sqlstate=23503", "constraint="} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected diagnostic %q in error %q", want, msg)
		}
	}
}
