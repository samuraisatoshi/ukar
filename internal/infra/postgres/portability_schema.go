package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

type portabilityQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type liveColumnMeta struct {
	Exists           bool
	NotNull          bool
	HasDefault       bool
	IsIdentity       bool
	IsIdentityAlways bool
}

type catalogRef struct {
	ChildTable  string
	ChildCol    string
	ParentTable string
	ParentCol   string
}

func liveTableColumns(ctx context.Context, q portabilityQuerier, table string) (map[string]liveColumnMeta, error) {
	rows, err := q.Query(ctx, `
		SELECT column_name,
		       is_nullable = 'NO',
		       column_default IS NOT NULL,
		       is_identity = 'YES',
		       COALESCE(identity_generation, '') = 'ALWAYS'
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name = $1
		  AND (is_generated IS NULL OR is_generated = 'NEVER')`, table)
	if err != nil {
		return nil, fmt.Errorf("portability: query columns for %s: %w", table, err)
	}
	defer rows.Close()
	cols := make(map[string]liveColumnMeta)
	for rows.Next() {
		var name string
		var meta liveColumnMeta
		if err := rows.Scan(&name, &meta.NotNull, &meta.HasDefault, &meta.IsIdentity, &meta.IsIdentityAlways); err != nil {
			return nil, err
		}
		meta.Exists = true
		cols[name] = meta
	}
	return cols, rows.Err()
}

// isCatalogTable reports whether table is a global lookup table rather than workspace-scoped data.
func isCatalogTable(table string, liveCols map[string]liveColumnMeta) bool {
	if table == "workspaces" {
		return false
	}
	if _, isChild := portabilityChildQueries[table]; isChild {
		return false
	}
	return !liveCols["workspace_id"].Exists
}

// topoSortNonDeferrableTables orders catalog tables first, then workspaces, then workspace tables
// using only non-deferrable foreign-key edges so cycles like env_configs <-> env_snapshots
// resolve with the non-deferrable parent (env_configs) first.
func topoSortNonDeferrableTables(ctx context.Context, q portabilityQuerier, tables []string, catalogSet map[string]bool) ([]string, error) {
	inSet := make(map[string]bool, len(tables))
	for _, t := range tables {
		inSet[t] = true
	}
	deps := make(map[string][]string, len(tables))
	rows, err := q.Query(ctx, `
		SELECT src.relname AS child_table, tgt.relname AS parent_table
		FROM pg_constraint con
		JOIN pg_class src ON src.oid = con.conrelid
		JOIN pg_namespace sn ON sn.oid = src.relnamespace
		JOIN pg_class tgt ON tgt.oid = con.confrelid
		JOIN pg_namespace tn ON tn.oid = tgt.relnamespace
		WHERE con.contype = 'f'
		  AND NOT con.condeferrable
		  AND sn.nspname = 'public'
		  AND tn.nspname = 'public'`)
	if err != nil {
		return nil, fmt.Errorf("portability: read non-deferrable fk graph: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var child, parent string
		if err := rows.Scan(&child, &parent); err != nil {
			return nil, err
		}
		if child != parent && inSet[child] && inSet[parent] {
			deps[child] = append(deps[child], parent)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortedAll := append([]string(nil), tables...)
	sort.Strings(sortedAll)

	visited := make(map[string]bool, len(tables))
	var ordered []string
	var visit func(string)
	visit = func(name string) {
		if visited[name] {
			return
		}
		visited[name] = true
		pList := deps[name]
		sort.Strings(pList)
		for _, p := range pList {
			visit(p)
		}
		ordered = append(ordered, name)
	}
	for _, t := range sortedAll {
		if catalogSet[t] {
			visit(t)
		}
	}
	if inSet["workspaces"] {
		visit("workspaces")
	}
	for _, t := range sortedAll {
		visit(t)
	}
	return ordered, nil
}

// queryFKColsReferencing returns nullable single-column FK columns on table referencing targetTable.
func queryFKColsReferencing(ctx context.Context, q portabilityQuerier, table, targetTable string) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT a.attname
		FROM pg_constraint con
		JOIN pg_class src ON src.oid = con.conrelid
		JOIN pg_namespace sn ON sn.oid = src.relnamespace
		JOIN pg_class tgt ON tgt.oid = con.confrelid
		JOIN pg_namespace tn ON tn.oid = tgt.relnamespace
		JOIN pg_attribute a ON a.attrelid = src.oid AND a.attnum = con.conkey[1]
		WHERE con.contype = 'f'
		  AND sn.nspname = 'public' AND tn.nspname = 'public'
		  AND src.relname = $1 AND tgt.relname = $2
		  AND array_length(con.conkey, 1) = 1
		  AND NOT a.attnotnull
		ORDER BY a.attname`, table, targetTable)
	if err != nil {
		return nil, fmt.Errorf("portability: query fk cols %s -> %s: %w", table, targetTable, err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// queryNullableSelfRefFKCols returns nullable columns participating in non-deferrable
// self-referential FKs on table (supports composite keys such as (workspace_id, parent_id)).
func queryNullableSelfRefFKCols(ctx context.Context, q portabilityQuerier, table string) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT a.attname
		FROM pg_constraint con
		JOIN pg_class src ON src.oid = con.conrelid
		JOIN pg_namespace sn ON sn.oid = src.relnamespace
		JOIN pg_attribute a ON a.attrelid = src.oid AND a.attnum = ANY(con.conkey)
		WHERE con.contype = 'f'
		  AND NOT con.condeferrable
		  AND con.conrelid = con.confrelid
		  AND sn.nspname = 'public'
		  AND src.relname = $1
		  AND NOT a.attnotnull
		ORDER BY a.attname`, table)
	if err != nil {
		return nil, fmt.Errorf("portability: query self-ref fk cols for %s: %w", table, err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// queryTablePrimaryKeyCols returns primary key column names in ordinal key order.
func queryTablePrimaryKeyCols(ctx context.Context, q portabilityQuerier, table string) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT a.attname
		FROM pg_index idx
		JOIN pg_class tbl ON tbl.oid = idx.indrelid
		JOIN pg_namespace ns ON ns.oid = tbl.relnamespace
		JOIN unnest(idx.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute a ON a.attrelid = tbl.oid AND a.attnum = k.attnum
		WHERE idx.indisprimary
		  AND ns.nspname = 'public'
		  AND tbl.relname = $1
		ORDER BY k.ord`, table)
	if err != nil {
		return nil, fmt.Errorf("portability: query primary key for %s: %w", table, err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// queryCatalogRefs returns single-column FKs from wsTables to non-workspace lookup tables
// (excluding embeddings and server-scoped excluded tables).
func queryCatalogRefs(ctx context.Context, q portabilityQuerier, wsTables []string) ([]catalogRef, error) {
	if len(wsTables) == 0 {
		return nil, nil
	}
	inWS := make(map[string]bool, len(wsTables))
	for _, t := range wsTables {
		inWS[t] = true
	}
	rows, err := q.Query(ctx, `
		SELECT src.relname, sa.attname, tgt.relname, ta.attname
		FROM pg_constraint con
		JOIN pg_class src ON src.oid = con.conrelid
		JOIN pg_namespace sn ON sn.oid = src.relnamespace
		JOIN pg_class tgt ON tgt.oid = con.confrelid
		JOIN pg_namespace tn ON tn.oid = tgt.relnamespace
		JOIN pg_attribute sa ON sa.attrelid = src.oid AND sa.attnum = con.conkey[1]
		JOIN pg_attribute ta ON ta.attrelid = tgt.oid AND ta.attnum = con.confkey[1]
		WHERE con.contype = 'f'
		  AND sn.nspname = 'public' AND tn.nspname = 'public'
		  AND array_length(con.conkey, 1) = 1
		  AND array_length(con.confkey, 1) = 1
		ORDER BY tgt.relname, src.relname, sa.attname`)
	if err != nil {
		return nil, fmt.Errorf("portability: query catalog refs: %w", err)
	}
	defer rows.Close()
	var refs []catalogRef
	for rows.Next() {
		var r catalogRef
		if err := rows.Scan(&r.ChildTable, &r.ChildCol, &r.ParentTable, &r.ParentCol); err != nil {
			return nil, err
		}
		if !inWS[r.ChildTable] || inWS[r.ParentTable] {
			continue
		}
		if r.ParentTable == "embeddings" || portabilityExcludedTables[r.ParentTable] {
			continue
		}
		refs = append(refs, r)
	}
	return refs, rows.Err()
}

// wrapImportPgError wraps PostgreSQL errors with sanitized structural context only
// (never SQL text or row payload values) so callers can diagnose failures safely.
func wrapImportPgError(table string, rowNum int64, err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return fmt.Errorf("%w: table=%s row=%d: %v", portability.ErrImportLoadFailed, table, rowNum, err)
	}
	parts := []string{
		"table=" + table,
		fmt.Sprintf("row=%d", rowNum),
		"sqlstate=" + pgErr.Code,
	}
	if pgErr.ConstraintName != "" {
		parts = append(parts, "constraint="+pgErr.ConstraintName)
	}
	if pgErr.ColumnName != "" {
		parts = append(parts, "column="+pgErr.ColumnName)
	}
	return fmt.Errorf("%w: %s", portability.ErrImportLoadFailed, strings.Join(parts, " "))
}
