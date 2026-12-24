package postgres

// pg_secsurf_report_store.go — the security surface report store (CD-SECSURF-EVALUATOR, migration 0160).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// PgSecSurfReportStore writes and reads secsurf_reports.
type PgSecSurfReportStore struct{ pool *pgxpool.Pool }

// NewPgSecSurfReportStore returns a store on pool.
func NewPgSecSurfReportStore(pool *pgxpool.Pool) *PgSecSurfReportStore {
	return &PgSecSurfReportStore{pool: pool}
}

// Save stores the report bytes under its key. A key that is already stored with other bytes is an
// error: one key must give one report.
func (s *PgSecSurfReportStore) Save(ctx context.Context, rep secsurface.Report, raw []byte) error {
	summary, err := json.Marshal(rep.Summary)
	if err != nil {
		return fmt.Errorf("pg_secsurf_report_store: summary of %s: %w", rep.Key, err)
	}
	if _, err := s.pool.Exec(ctx, `
INSERT INTO secsurf_reports (report_key, workspace_id, commit_sha, clean, summary, report_json)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (report_key) DO NOTHING`,
		rep.Key, rep.Workspace, rep.Commit, rep.Summary.Clean, summary, string(raw)); err != nil {
		return fmt.Errorf("pg_secsurf_report_store: insert %s: %w", rep.Key, err)
	}
	stored, found, err := s.Get(ctx, rep.Key)
	if err != nil {
		return err
	}
	if !found || string(stored) != string(raw) {
		return fmt.Errorf("pg_secsurf_report_store: key %s is stored with another report; the evaluation is not deterministic", rep.Key)
	}
	return nil
}

// Get gives the report bytes of a key.
func (s *PgSecSurfReportStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	var raw string
	err := s.pool.QueryRow(ctx, `SELECT report_json FROM secsurf_reports WHERE report_key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("pg_secsurf_report_store: get %s: %w", key, err)
	}
	return []byte(raw), true, nil
}
