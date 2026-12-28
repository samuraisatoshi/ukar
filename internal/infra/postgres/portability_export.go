package postgres

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

var (
	// Tables excluded because they are server-scoped, cross-workspace, or ephemeral.
	portabilityExcludedTables = map[string]bool{
		"mcp_api_keys":        true,
		"a2a_apikey_bindings": true,
		"workspace_deps":      true,
		"workspace_dep_graph": true,
		"async_bash_jobs":     true,
		"agent_presence":      true,
	}
	// Secret-bearing tables omitted unless IncludeSecrets is explicitly set.
	portabilitySecretTables = map[string]bool{
		"a2a_identity_secret": true,
		"workspace_envs":      true,
	}
	// FK-child tables without a direct workspace_id column.
	portabilityChildQueries = map[string]string{
		"ctx_checkpoints":        `session_id IN (SELECT id FROM ctx_sessions WHERE workspace_id=$1)`,
		"deploy_gates":           `pipeline_id IN (SELECT id FROM deploy_pipelines WHERE workspace_id=$1)`,
		"deploy_pipeline_events": `pipeline_id IN (SELECT id FROM deploy_pipelines WHERE workspace_id=$1)`,
		"env_snapshots":          `env_config_id IN (SELECT id FROM env_configs WHERE workspace_id=$1)`,
		"env_merge_resolutions":  `snapshot_hash IN (SELECT hash FROM env_snapshots WHERE env_config_id IN (SELECT id FROM env_configs WHERE workspace_id=$1))`,
	}
)

var _ portability.ExportStorePort = (*PgPortabilityStore)(nil)

// PgPortabilityStore exports and imports workspace-scoped PostgreSQL tables.
type PgPortabilityStore struct {
	pool *pgxpool.Pool
}

// NewPgPortabilityStore constructs a PgPortabilityStore backed by pool.
func NewPgPortabilityStore(pool *pgxpool.Pool) *PgPortabilityStore {
	return &PgPortabilityStore{pool: pool}
}

// SchemaVersion returns the applied migration version and fails closed when dirty.
func (s *PgPortabilityStore) SchemaVersion(ctx context.Context) (int64, error) {
	return readSchemaVersionTx(ctx, s.pool)
}

type schemaQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func readSchemaVersionTx(ctx context.Context, q schemaQuerier) (int64, error) {
	var exists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("portability: probe schema_migrations: %w", err)
	}
	if !exists {
		return 0, nil
	}
	var version int64
	var dirty bool
	err := q.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations LIMIT 1`).Scan(&version, &dirty)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("portability: read schema_migrations: %w", err)
	}
	if dirty {
		return 0, fmt.Errorf("%w: version=%d", portability.ErrDirtySchema, version)
	}
	if version < 0 {
		return 0, nil
	}
	return version, nil
}

// ExportWorkspaceTables discovers workspace-scoped tables (plus referenced lookup catalogs)
// in non-deferrable FK order and streams NDJSON files.
func (s *PgPortabilityStore) ExportWorkspaceTables(ctx context.Context, req portability.ExportTablesRequest) (portability.ExportTablesResult, error) {
	schemaVer, err := s.SchemaVersion(ctx)
	if err != nil {
		return portability.ExportTablesResult{}, err
	}
	if err := os.MkdirAll(req.TablesDir, 0o755); err != nil {
		return portability.ExportTablesResult{}, fmt.Errorf("portability: create tables dir: %w", err)
	}
	candidates, err := s.discoverExportTables(ctx, req.IncludeSecrets, req.IncludeEmbeddings)
	if err != nil {
		return portability.ExportTablesResult{}, err
	}
	ordered, err := topoSortNonDeferrableTables(ctx, s.pool, candidates, nil)
	if err != nil {
		return portability.ExportTablesResult{}, err
	}
	var wsEntries []portability.TableEntry
	var nonEmptyWS []string
	var rawTotal int64
	for _, tbl := range ordered {
		var nullCols []string
		if !req.IncludeEmbeddings {
			nullCols, err = queryFKColsReferencing(ctx, s.pool, tbl, "embeddings")
			if err != nil {
				return portability.ExportTablesResult{}, err
			}
		}
		entry, err := s.streamTableNDJSON(ctx, tbl, req.WorkspaceID, req.TablesDir, req.IncludeSecrets, nullCols)
		if err != nil {
			return portability.ExportTablesResult{}, fmt.Errorf("portability: export table %s: %w", tbl, err)
		}
		if entry.RowCount == 0 && tbl != "workspaces" {
			_ = os.Remove(filepath.Join(req.TablesDir, tbl+".ndjson"))
			continue
		}
		wsEntries = append(wsEntries, entry)
		nonEmptyWS = append(nonEmptyWS, tbl)
		rawTotal += entry.Bytes
	}

	catalogEntries, catBytes, err := s.exportReferencedCatalogs(ctx, nonEmptyWS, req.WorkspaceID, req.TablesDir, req.IncludeSecrets)
	if err != nil {
		return portability.ExportTablesResult{}, err
	}
	entries := make([]portability.TableEntry, 0, len(catalogEntries)+len(wsEntries))
	entries = append(entries, catalogEntries...)
	entries = append(entries, wsEntries...)
	rawTotal += catBytes

	return portability.ExportTablesResult{
		SchemaVersion: schemaVer,
		Tables:        entries,
		RawBytes:      rawTotal,
	}, nil
}

func (s *PgPortabilityStore) discoverExportTables(ctx context.Context, includeSecrets, includeEmbeddings bool) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT c.table_name
		FROM information_schema.columns c
		JOIN information_schema.tables t
		  ON t.table_schema = c.table_schema AND t.table_name = c.table_name
		WHERE c.table_schema = 'public'
		  AND t.table_type = 'BASE TABLE'
		  AND (c.column_name = 'workspace_id' OR c.table_name = 'workspaces')
		ORDER BY c.table_name`)
	if err != nil {
		return nil, fmt.Errorf("portability: discover tables: %w", err)
	}
	defer rows.Close()
	set := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("portability: scan table name: %w", err)
		}
		set[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	childRows, err := s.pool.Query(ctx, `
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`)
	if err != nil {
		return nil, fmt.Errorf("portability: list base tables: %w", err)
	}
	defer childRows.Close()
	for childRows.Next() {
		var name string
		if err := childRows.Scan(&name); err != nil {
			return nil, err
		}
		if _, ok := portabilityChildQueries[name]; ok {
			set[name] = true
		}
	}
	if err := childRows.Err(); err != nil {
		return nil, err
	}
	var out []string
	for name := range set {
		if portabilityExcludedTables[name] {
			continue
		}
		if !includeSecrets && portabilitySecretTables[name] {
			continue
		}
		if !includeEmbeddings && name == "embeddings" {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (s *PgPortabilityStore) exportReferencedCatalogs(ctx context.Context, wsTables []string, workspaceID, tablesDir string, includeSecrets bool) ([]portability.TableEntry, int64, error) {
	refs, err := queryCatalogRefs(ctx, s.pool, wsTables)
	if err != nil {
		return nil, 0, err
	}
	if len(refs) == 0 {
		return nil, 0, nil
	}
	byParent := make(map[string][]catalogRef)
	for _, r := range refs {
		byParent[r.ParentTable] = append(byParent[r.ParentTable], r)
	}
	catTables := make([]string, 0, len(byParent))
	catSet := make(map[string]bool, len(byParent))
	for pt := range byParent {
		catTables = append(catTables, pt)
		catSet[pt] = true
	}
	orderedCats, err := topoSortNonDeferrableTables(ctx, s.pool, catTables, catSet)
	if err != nil {
		return nil, 0, err
	}
	var entries []portability.TableEntry
	var rawTotal int64
	for _, pt := range orderedCats {
		entry, err := s.streamCatalogNDJSON(ctx, pt, byParent[pt], workspaceID, tablesDir, includeSecrets)
		if err != nil {
			return nil, 0, fmt.Errorf("portability: export catalog %s: %w", pt, err)
		}
		if entry.RowCount == 0 {
			_ = os.Remove(filepath.Join(tablesDir, pt+".ndjson"))
			continue
		}
		entry.Catalog = true
		entries = append(entries, entry)
		rawTotal += entry.Bytes
	}
	return entries, rawTotal, nil
}

func exportWhereClause(table string, includeSecrets bool) string {
	if table == "workspaces" {
		return `id = $1`
	}
	if clause, ok := portabilityChildQueries[table]; ok {
		return clause
	}
	if table == "iac_config" && !includeSecrets {
		return `workspace_id = $1 AND NOT secret`
	}
	return `workspace_id = $1`
}

func buildRowJSONExpr(nullCols []string) string {
	if len(nullCols) == 0 {
		return `row_to_json(t)::text`
	}
	pairs := make([]string, 0, len(nullCols)*2)
	for _, col := range nullCols {
		escaped := strings.ReplaceAll(col, `'`, `''`)
		pairs = append(pairs, fmt.Sprintf(`'%s', NULL::jsonb`, escaped))
	}
	return fmt.Sprintf(`(to_jsonb(t) || jsonb_build_object(%s))::text`, strings.Join(pairs, ", "))
}

func (s *PgPortabilityStore) streamTableNDJSON(ctx context.Context, table, workspaceID, tablesDir string, includeSecrets bool, nullCols []string) (portability.TableEntry, error) {
	q := fmt.Sprintf(`SELECT %s FROM %s t WHERE %s`,
		buildRowJSONExpr(nullCols),
		pgx.Identifier{table}.Sanitize(),
		exportWhereClause(table, includeSecrets))
	return s.streamQueryNDJSON(ctx, table, tablesDir, q, workspaceID)
}

func (s *PgPortabilityStore) streamCatalogNDJSON(ctx context.Context, parentTable string, refs []catalogRef, workspaceID, tablesDir string, includeSecrets bool) (portability.TableEntry, error) {
	parentIdent := pgx.Identifier{parentTable}.Sanitize()
	parentCol := refs[0].ParentCol
	parentColIdent := pgx.Identifier{parentCol}.Sanitize()

	var unions []string
	for _, r := range refs {
		if r.ParentCol != parentCol {
			continue
		}
		childIdent := pgx.Identifier{r.ChildTable}.Sanitize()
		childColIdent := pgx.Identifier{r.ChildCol}.Sanitize()
		unions = append(unions, fmt.Sprintf(
			`SELECT DISTINCT %s AS ref_id FROM %s WHERE (%s) AND %s IS NOT NULL`,
			childColIdent, childIdent, exportWhereClause(r.ChildTable, includeSecrets), childColIdent))
	}
	if len(unions) == 0 {
		return portability.TableEntry{Name: parentTable, RelPath: "tables/" + parentTable + ".ndjson"}, nil
	}
	seedSQL := strings.Join(unions, " UNION ")
	selfCols, err := queryNullableSelfRefFKCols(ctx, s.pool, parentTable)
	if err != nil {
		return portability.TableEntry{}, err
	}
	var q string
	if len(selfCols) == 1 {
		selfIdent := pgx.Identifier{selfCols[0]}.Sanitize()
		q = fmt.Sprintf(
			`WITH RECURSIVE cat_ids(ref_id) AS (SELECT DISTINCT ref_id FROM (%s) AS seed UNION SELECT p.%s FROM %s p JOIN cat_ids c ON p.%s = c.ref_id WHERE p.%s IS NOT NULL) SELECT row_to_json(t)::text FROM %s t WHERE t.%s IN (SELECT ref_id FROM cat_ids)`,
			seedSQL, selfIdent, parentIdent, parentColIdent, selfIdent, parentIdent, parentColIdent)
	} else {
		q = fmt.Sprintf(`SELECT row_to_json(t)::text FROM %s t WHERE t.%s IN (%s)`,
			parentIdent, parentColIdent, seedSQL)
	}
	return s.streamQueryNDJSON(ctx, parentTable, tablesDir, q, workspaceID)
}

func (s *PgPortabilityStore) streamQueryNDJSON(ctx context.Context, table, tablesDir, query string, args ...any) (portability.TableEntry, error) {
	relPath := "tables/" + table + ".ndjson"
	outPath := filepath.Join(tablesDir, table+".ndjson")
	f, err := os.Create(outPath)
	if err != nil {
		return portability.TableEntry{}, err
	}
	defer f.Close()
	h := sha256.New()
	bw := bufio.NewWriterSize(io.MultiWriter(f, h), 64*1024)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return portability.TableEntry{}, err
	}
	defer rows.Close()
	var count, written int64
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return portability.TableEntry{}, err
		}
		n, err := bw.WriteString(line)
		if err != nil {
			return portability.TableEntry{}, err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return portability.TableEntry{}, err
		}
		written += int64(n + 1)
		count++
	}
	if err := rows.Err(); err != nil {
		return portability.TableEntry{}, err
	}
	if err := bw.Flush(); err != nil {
		return portability.TableEntry{}, err
	}
	if err := f.Close(); err != nil {
		return portability.TableEntry{}, err
	}
	return portability.TableEntry{
		Name:     table,
		RelPath:  relPath,
		RowCount: count,
		Bytes:    written,
		SHA256:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}
