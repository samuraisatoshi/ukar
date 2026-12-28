package postgres

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

var _ portability.ImportStorePort = (*PgPortabilityStore)(nil)

// WorkspaceExists reports whether a workspace ID already exists (case-insensitive).
func (s *PgPortabilityStore) WorkspaceExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE lower(id)=lower($1))`, id).Scan(&exists); err != nil {
		return false, fmt.Errorf("portability: check workspace exists: %w", err)
	}
	return exists, nil
}

// DirectoryOwner returns the owning workspace ID if dir is already registered.
func (s *PgPortabilityStore) DirectoryOwner(ctx context.Context, dir string) (string, bool, error) {
	clean := filepath.Clean(dir)
	var owner string
	err := s.pool.QueryRow(ctx, `SELECT id FROM workspaces WHERE directory=$1 LIMIT 1`, clean).Scan(&owner)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("portability: check directory owner: %w", err)
	}
	return owner, true, nil
}

type tableLoadPlan struct {
	entry           portability.TableEntry
	liveCols        map[string]liveColumnMeta
	isCatalog       bool
	embeddingFKCols []string
	wsFKCols        []string
	selfRefCols     []string
	pkCols          []string
}

type deferredSelfRefUpdate struct {
	rowNum   int64
	pkVals   []any
	selfVals map[string]any
}

// ImportWorkspaceTx loads all NDJSON tables directly from MountPoint inside one atomic transaction.
func (s *PgPortabilityStore) ImportWorkspaceTx(ctx context.Context, req portability.ImportTxRequest) (portability.ImportTxResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return portability.ImportTxResult{}, fmt.Errorf("portability: begin import tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL DEFERRED`); err != nil {
		return portability.ImportTxResult{}, fmt.Errorf("portability: defer constraints: %w", err)
	}

	localSchema, err := readSchemaVersionTx(ctx, tx)
	if err != nil {
		return portability.ImportTxResult{}, err
	}
	if localSchema > 0 && req.Manifest.SchemaVersion > localSchema {
		return portability.ImportTxResult{}, fmt.Errorf("%w: bundle=%d local=%d",
			portability.ErrSchemaMismatch, req.Manifest.SchemaVersion, localSchema)
	}

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE lower(id)=lower($1))`, req.EffectiveWorkspaceID).Scan(&exists); err != nil {
		return portability.ImportTxResult{}, fmt.Errorf("portability: tx check workspace collision: %w", err)
	}
	if exists {
		return portability.ImportTxResult{}, fmt.Errorf("%w: %s", portability.ErrWorkspaceCollision, req.EffectiveWorkspaceID)
	}

	var dirOwner string
	err = tx.QueryRow(ctx, `SELECT id FROM workspaces WHERE directory=$1 LIMIT 1`, filepath.Clean(req.TargetDir)).Scan(&dirOwner)
	if err == nil {
		return portability.ImportTxResult{}, fmt.Errorf("%w: %s owned by %s", portability.ErrDirectoryConflict, req.TargetDir, dirOwner)
	}
	if err != pgx.ErrNoRows {
		return portability.ImportTxResult{}, fmt.Errorf("portability: tx check directory conflict: %w", err)
	}

	// Re-order tables against the live target DB non-deferrable FK graph so older archives load cleanly.
	entryByName := make(map[string]portability.TableEntry, len(req.Manifest.Tables))
	colsByName := make(map[string]map[string]liveColumnMeta, len(req.Manifest.Tables))
	catalogSet := make(map[string]bool)
	presentNames := make([]string, 0, len(req.Manifest.Tables))
	hasEmbeddings := false
	for _, entry := range req.Manifest.Tables {
		if entry.Name == "embeddings" && entry.RowCount > 0 {
			hasEmbeddings = true
		}
		cols, err := liveTableColumns(ctx, tx, entry.Name)
		if err != nil {
			return portability.ImportTxResult{}, err
		}
		if len(cols) == 0 {
			continue
		}
		if _, dup := entryByName[entry.Name]; dup {
			continue
		}
		entryByName[entry.Name] = entry
		colsByName[entry.Name] = cols
		if entry.Catalog || isCatalogTable(entry.Name, cols) {
			catalogSet[entry.Name] = true
		}
		presentNames = append(presentNames, entry.Name)
	}
	orderedNames, err := topoSortNonDeferrableTables(ctx, tx, presentNames, catalogSet)
	if err != nil {
		return portability.ImportTxResult{}, err
	}

	var totalRows int64
	tablesLoaded := 0
	for _, tbl := range orderedNames {
		plan, err := buildTableLoadPlan(ctx, tx, entryByName[tbl], colsByName[tbl], catalogSet[tbl], hasEmbeddings)
		if err != nil {
			return portability.ImportTxResult{}, err
		}
		rc, err := openBundleEntry(req, plan.entry.RelPath)
		if err != nil {
			return portability.ImportTxResult{}, fmt.Errorf("portability: open table %s: %w", tbl, err)
		}
		loaded, err := loadTableFromNDJSON(ctx, tx, plan, rc, req)
		_ = rc.Close()
		if err != nil {
			return portability.ImportTxResult{}, err
		}
		if err := resetTableSequences(ctx, tx, tbl, plan.liveCols); err != nil {
			return portability.ImportTxResult{}, fmt.Errorf("portability: reset sequence for %s: %w", tbl, err)
		}
		totalRows += loaded
		tablesLoaded++
	}

	if req.PreCommit != nil {
		if err := req.PreCommit(ctx); err != nil {
			return portability.ImportTxResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return portability.ImportTxResult{}, fmt.Errorf("portability: commit import tx: %w", err)
	}
	return portability.ImportTxResult{TablesImported: tablesLoaded, TotalRows: totalRows}, nil
}

func openBundleEntry(req portability.ImportTxRequest, relPath string) (io.ReadCloser, error) {
	if req.Archive != nil {
		if err := portability.ValidateRelativePath(relPath); err != nil {
			return nil, err
		}
		return req.Archive.Open(relPath)
	}
	ndjsonPath, err := portability.ConfineJoin(req.MountPoint, relPath)
	if err != nil {
		return nil, err
	}
	return os.Open(ndjsonPath)
}

func buildTableLoadPlan(ctx context.Context, tx pgx.Tx, entry portability.TableEntry, cols map[string]liveColumnMeta, isCatalog, hasEmbeddings bool) (tableLoadPlan, error) {
	plan := tableLoadPlan{
		entry:     entry,
		liveCols:  cols,
		isCatalog: isCatalog,
	}
	var err error
	if !hasEmbeddings {
		plan.embeddingFKCols, err = queryFKColsReferencing(ctx, tx, entry.Name, "embeddings")
		if err != nil {
			return plan, err
		}
	}
	if entry.Name != "workspaces" && !isCatalog {
		plan.wsFKCols, err = queryFKColsReferencing(ctx, tx, entry.Name, "workspaces")
		if err != nil {
			return plan, err
		}
	}
	if entry.Name != "workspaces" {
		plan.selfRefCols, err = queryNullableSelfRefFKCols(ctx, tx, entry.Name)
		if err != nil {
			return plan, err
		}
		if len(plan.selfRefCols) > 0 {
			plan.pkCols, err = queryTablePrimaryKeyCols(ctx, tx, entry.Name)
			if err != nil {
				return plan, err
			}
		}
	}
	return plan, nil
}

func loadTableFromNDJSON(ctx context.Context, tx pgx.Tx, plan tableLoadPlan, r io.Reader, req portability.ImportTxRequest) (int64, error) {
	table := plan.entry.Name
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	tableIdent := pgx.Identifier{table}.Sanitize()
	useTwoPass := len(plan.selfRefCols) > 0 && len(plan.pkCols) > 0

	var count int64
	var deferred []deferredSelfRefUpdate
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return count, fmt.Errorf("portability: table=%s decode row %d: %w", table, count+1, err)
		}
		if err := rewriteRowForTarget(ctx, tx, plan, row, req); err != nil {
			return count, wrapImportPgError(table, count+1, err)
		}
		if useTwoPass {
			if upd, ok := extractDeferredSelfRefs(row, plan.pkCols, plan.selfRefCols, count+1); ok {
				deferred = append(deferred, upd)
			}
		}
		cols := make([]string, 0, len(row))
		needsOverriding := false
		for k, v := range row {
			meta, ok := plan.liveCols[k]
			if !ok {
				continue
			}
			// Omit explicit NULL on NOT NULL DEFAULT/IDENTITY columns so PostgreSQL applies defaults.
			if v == nil && meta.NotNull && (meta.HasDefault || meta.IsIdentity) {
				continue
			}
			if meta.IsIdentityAlways {
				needsOverriding = true
			}
			cols = append(cols, k)
		}
		sort.Strings(cols)
		if len(cols) == 0 {
			continue
		}
		quoted := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = pgx.Identifier{c}.Sanitize()
		}
		colList := strings.Join(quoted, ", ")
		rawRow, err := json.Marshal(row)
		if err != nil {
			return count, err
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, `INSERT INTO %s (%s)`, tableIdent, colList)
		if needsOverriding {
			sb.WriteString(` OVERRIDING SYSTEM VALUE`)
		}
		fmt.Fprintf(&sb, ` SELECT %s FROM jsonb_populate_record(NULL::%s, $1::jsonb)`, colList, tableIdent)
		if plan.isCatalog {
			sb.WriteString(` ON CONFLICT DO NOTHING`)
		}
		if _, err := tx.Exec(ctx, sb.String(), string(rawRow)); err != nil {
			return count, wrapImportPgError(table, count+1, err)
		}
		count++
	}
	if err := sc.Err(); err != nil {
		return count, fmt.Errorf("portability: read table %s: %w", table, err)
	}
	if err := applyDeferredSelfRefUpdates(ctx, tx, plan, deferred); err != nil {
		return count, err
	}
	return count, nil
}

func extractDeferredSelfRefs(row map[string]any, pkCols, selfRefCols []string, rowNum int64) (deferredSelfRefUpdate, bool) {
	selfVals := make(map[string]any)
	for _, col := range selfRefCols {
		if v, present := row[col]; present && v != nil {
			selfVals[col] = v
		}
	}
	if len(selfVals) == 0 {
		return deferredSelfRefUpdate{}, false
	}
	pkVals := make([]any, len(pkCols))
	for i, pk := range pkCols {
		v, ok := row[pk]
		if !ok || v == nil {
			return deferredSelfRefUpdate{}, false
		}
		pkVals[i] = v
	}
	for col := range selfVals {
		row[col] = nil
	}
	return deferredSelfRefUpdate{rowNum: rowNum, pkVals: pkVals, selfVals: selfVals}, true
}

func applyDeferredSelfRefUpdates(ctx context.Context, tx pgx.Tx, plan tableLoadPlan, updates []deferredSelfRefUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	tableIdent := pgx.Identifier{plan.entry.Name}.Sanitize()
	for _, upd := range updates {
		cols := make([]string, 0, len(upd.selfVals))
		for c := range upd.selfVals {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		args := make([]any, 0, len(cols)+len(plan.pkCols))
		setParts := make([]string, len(cols))
		nullGuards := make([]string, 0, len(cols))
		for i, c := range cols {
			ci := pgx.Identifier{c}.Sanitize()
			setParts[i] = fmt.Sprintf(`%s = $%d`, ci, i+1)
			args = append(args, upd.selfVals[c])
			if plan.isCatalog {
				nullGuards = append(nullGuards, fmt.Sprintf(`%s IS NULL`, ci))
			}
		}
		whereParts := make([]string, len(plan.pkCols))
		for i, pk := range plan.pkCols {
			whereParts[i] = fmt.Sprintf(`%s = $%d`, pgx.Identifier{pk}.Sanitize(), len(cols)+i+1)
			args = append(args, upd.pkVals[i])
		}
		whereParts = append(whereParts, nullGuards...)
		q := fmt.Sprintf(`UPDATE %s SET %s WHERE %s`,
			tableIdent, strings.Join(setParts, ", "), strings.Join(whereParts, " AND "))
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return wrapImportPgError(plan.entry.Name, upd.rowNum, err)
		}
	}
	return nil
}

func rewriteRowForTarget(ctx context.Context, tx pgx.Tx, plan tableLoadPlan, row map[string]any, req portability.ImportTxRequest) error {
	table := plan.entry.Name
	if table == "workspaces" {
		row["id"] = req.EffectiveWorkspaceID
		row["directory"] = filepath.Clean(req.TargetDir)
		if strings.TrimSpace(req.TargetGitRoot) != "" {
			row["git_root"] = filepath.Clean(req.TargetGitRoot)
		} else if plan.liveCols["git_root"].Exists {
			row["git_root"] = ""
		}
		if pid, ok := row["parent_id"].(string); ok && strings.TrimSpace(pid) != "" {
			var parentExists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1)`, pid).Scan(&parentExists); err != nil {
				return err
			}
			if !parentExists {
				row["parent_id"] = nil
			}
		}
		return nil
	}
	if plan.isCatalog {
		return nil
	}
	if plan.liveCols["workspace_id"].Exists {
		if _, present := row["workspace_id"]; present {
			row["workspace_id"] = req.EffectiveWorkspaceID
		}
	}
	for _, col := range plan.embeddingFKCols {
		if _, present := row[col]; present {
			row[col] = nil
		}
	}
	for _, col := range plan.wsFKCols {
		refID, ok := row[col].(string)
		if !ok || strings.TrimSpace(refID) == "" {
			continue
		}
		if refID == req.Manifest.SourceWorkspaceID {
			row[col] = req.EffectiveWorkspaceID
			continue
		}
		var parentExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1)`, refID).Scan(&parentExists); err != nil {
			return err
		}
		if !parentExists {
			row[col] = nil
		}
	}
	return nil
}

func resetTableSequences(ctx context.Context, tx pgx.Tx, table string, liveCols map[string]liveColumnMeta) error {
	tableIdent := pgx.Identifier{table}.Sanitize()
	for col := range liveCols {
		var seqName *string
		if err := tx.QueryRow(ctx, `SELECT pg_get_serial_sequence($1, $2)`, "public."+table, col).Scan(&seqName); err != nil {
			return err
		}
		if seqName == nil || *seqName == "" {
			continue
		}
		colIdent := pgx.Identifier{col}.Sanitize()
		q := fmt.Sprintf(`SELECT setval($1, COALESCE((SELECT MAX(%s) FROM %s), 1), (SELECT COUNT(*) > 0 FROM %s))`,
			colIdent, tableIdent, tableIdent)
		if _, err := tx.Exec(ctx, q, *seqName); err != nil {
			return err
		}
	}
	return nil
}
