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

// ImportWorkspaceTx loads all NDJSON tables directly from MountPoint inside one atomic transaction.
func (s *PgPortabilityStore) ImportWorkspaceTx(ctx context.Context, req portability.ImportTxRequest) (portability.ImportTxResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return portability.ImportTxResult{}, fmt.Errorf("portability: begin import tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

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

	var totalRows int64
	tablesLoaded := 0
	for _, entry := range req.Manifest.Tables {
		cols, err := liveTableColumns(ctx, tx, entry.Name)
		if err != nil {
			return portability.ImportTxResult{}, err
		}
		if len(cols) == 0 {
			continue
		}
		var rc io.ReadCloser
		if req.Archive != nil {
			if err := portability.ValidateRelativePath(entry.RelPath); err != nil {
				return portability.ImportTxResult{}, err
			}
			rc, err = req.Archive.Open(entry.RelPath)
		} else {
			var ndjsonPath string
			ndjsonPath, err = portability.ConfineJoin(req.MountPoint, entry.RelPath)
			if err == nil {
				rc, err = os.Open(ndjsonPath)
			}
		}
		if err != nil {
			return portability.ImportTxResult{}, fmt.Errorf("portability: open table %s: %w", entry.Name, err)
		}
		loaded, err := loadTableFromNDJSON(ctx, tx, entry.Name, rc, cols, req)
		_ = rc.Close()
		if err != nil {
			return portability.ImportTxResult{}, fmt.Errorf("portability: load table %s: %w", entry.Name, err)
		}
		if err := resetTableSequences(ctx, tx, entry.Name, cols); err != nil {
			return portability.ImportTxResult{}, fmt.Errorf("portability: reset sequence for %s: %w", entry.Name, err)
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

func liveTableColumns(ctx context.Context, tx pgx.Tx, table string) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name = $1
		  AND (is_generated IS NULL OR is_generated = 'NEVER')`, table)
	if err != nil {
		return nil, fmt.Errorf("portability: query columns for %s: %w", table, err)
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func loadTableFromNDJSON(ctx context.Context, tx pgx.Tx, table string, r io.Reader, liveCols map[string]bool, req portability.ImportTxRequest) (int64, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	tableIdent := pgx.Identifier{table}.Sanitize()
	var count int64
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return count, fmt.Errorf("decode row %d: %w", count+1, err)
		}
		if err := rewriteRowForTarget(ctx, tx, table, row, liveCols, req); err != nil {
			return count, err
		}
		cols := make([]string, 0, len(row))
		for k := range row {
			if liveCols[k] {
				cols = append(cols, k)
			}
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
		sql := fmt.Sprintf(`INSERT INTO %s (%s) SELECT %s FROM jsonb_populate_record(NULL::%s, $1::jsonb)`,
			tableIdent, colList, colList, tableIdent)
		if _, err := tx.Exec(ctx, sql, string(rawRow)); err != nil {
			return count, fmt.Errorf("insert row %d: %w", count+1, err)
		}
		count++
	}
	if err := sc.Err(); err != nil {
		return count, err
	}
	return count, nil
}

func rewriteRowForTarget(ctx context.Context, tx pgx.Tx, table string, row map[string]any, liveCols map[string]bool, req portability.ImportTxRequest) error {
	if table == "workspaces" {
		row["id"] = req.EffectiveWorkspaceID
		row["directory"] = filepath.Clean(req.TargetDir)
		if strings.TrimSpace(req.TargetGitRoot) != "" {
			row["git_root"] = filepath.Clean(req.TargetGitRoot)
		} else {
			// Clear stale source machine git_root when relocating without explicit override.
			if liveCols["git_root"] {
				row["git_root"] = ""
			}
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
	if liveCols["workspace_id"] {
		if _, present := row["workspace_id"]; present {
			row["workspace_id"] = req.EffectiveWorkspaceID
		}
	}
	return nil
}

func resetTableSequences(ctx context.Context, tx pgx.Tx, table string, liveCols map[string]bool) error {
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
