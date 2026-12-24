package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

var _ runbook.RunAuditStore = (*PgRunbookStore)(nil)

// RecordRun persists a runbook execution audit record.
func (s *PgRunbookStore) RecordRun(ctx context.Context, rec runbook.RunRecord) error {
	steps, err := json.Marshal(rec.Steps)
	if err != nil {
		return fmt.Errorf("pg_runbook: marshal step results: %w", err)
	}
	const q = `
INSERT INTO runbook_runs (id, workspace_id, runbook_id, status, actor, started_at, finished_at, steps, summary)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (workspace_id, id) DO NOTHING`
	if _, err := s.pool.Exec(ctx, q,
		rec.ID, rec.WorkspaceID, rec.RunbookID, string(rec.Status), rec.Actor,
		rec.StartedAt, rec.FinishedAt, steps, rec.Summary,
	); err != nil {
		return fmt.Errorf("pg_runbook: record run id=%q: %w", rec.ID, err)
	}
	return nil
}

// UpdateSummaries updates the step results (with summaries) and the run summary
// of an existing record — used by the async summarization goroutine.
func (s *PgRunbookStore) UpdateSummaries(ctx context.Context, rec runbook.RunRecord) error {
	steps, err := json.Marshal(rec.Steps)
	if err != nil {
		return fmt.Errorf("pg_runbook: marshal step results: %w", err)
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE runbook_runs SET steps=$3, summary=$4 WHERE workspace_id=$1 AND id=$2`,
		rec.WorkspaceID, rec.ID, steps, rec.Summary)
	if err != nil {
		return fmt.Errorf("pg_runbook: update summaries id=%q: %w", rec.ID, err)
	}
	return nil
}

// ListRuns returns recent runs for a workspace, optionally filtered by runbook.
func (s *PgRunbookStore) ListRuns(ctx context.Context, workspaceID, runbookID string, limit int) ([]runbook.RunRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, workspace_id, runbook_id, status, actor, started_at, finished_at, steps, summary
	      FROM runbook_runs WHERE workspace_id=$1`
	args := []any{workspaceID}
	if runbookID != "" {
		q += ` AND runbook_id=$2`
		args = append(args, runbookID)
	}
	q += fmt.Sprintf(` ORDER BY started_at DESC LIMIT %d`, limit)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_runbook: list runs ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []runbook.RunRecord
	for rows.Next() {
		var rec runbook.RunRecord
		var status string
		var steps []byte
		if err := rows.Scan(&rec.ID, &rec.WorkspaceID, &rec.RunbookID, &status,
			&rec.Actor, &rec.StartedAt, &rec.FinishedAt, &steps, &rec.Summary); err != nil {
			return nil, fmt.Errorf("pg_runbook: scan run: %w", err)
		}
		rec.Status = runbook.RunStatus(status)
		if len(steps) > 0 {
			if err := json.Unmarshal(steps, &rec.Steps); err != nil {
				return nil, fmt.Errorf("pg_runbook: unmarshal step results: %w", err)
			}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// PruneRuns deletes runs of a runbook older than olderThan, always keeping the
// most recent one, and returns the unique log directories of the deleted runs.
func (s *PgRunbookStore) PruneRuns(ctx context.Context, workspaceID, runbookID string, olderThan time.Time) ([]string, error) {
	const q = `
DELETE FROM runbook_runs
WHERE workspace_id=$1 AND runbook_id=$2 AND started_at < $3
  AND id <> (SELECT id FROM runbook_runs WHERE workspace_id=$1 AND runbook_id=$2 ORDER BY started_at DESC LIMIT 1)
RETURNING steps`
	rows, err := s.pool.Query(ctx, q, workspaceID, runbookID, olderThan)
	if err != nil {
		return nil, fmt.Errorf("pg_runbook: prune runs rb=%q: %w", runbookID, err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var dirs []string
	for rows.Next() {
		var steps []byte
		if err := rows.Scan(&steps); err != nil {
			return nil, fmt.Errorf("pg_runbook: prune scan: %w", err)
		}
		var sr []runbook.StepResult
		if len(steps) > 0 {
			_ = json.Unmarshal(steps, &sr)
		}
		for _, st := range sr {
			if st.LogPath == "" {
				continue
			}
			dir := filepath.Dir(st.LogPath)
			if !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs, rows.Err()
}
