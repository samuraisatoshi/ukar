package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
)

// Compile-time assertion — PgArtifactLedgerRepo satisfies the port.
var _ agentcontext.ArtifactRepository = (*PgArtifactLedgerRepo)(nil)

// PgArtifactLedgerRepo is the pgx/v5 adapter for ArtifactRecord, scoped to a
// single workspace.
type PgArtifactLedgerRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgArtifactLedgerRepo returns a repo bound to workspaceID.
func NewPgArtifactLedgerRepo(pool *pgxpool.Pool, workspaceID string) *PgArtifactLedgerRepo {
	return &PgArtifactLedgerRepo{pool: pool, workspaceID: workspaceID}
}

// RecordArtifacts idempotently records filePaths for cardID/epicID.
func (r *PgArtifactLedgerRepo) RecordArtifacts(ctx context.Context, cardID, epicID string, filePaths []string, recordedAt time.Time) error {
	const q = `
INSERT INTO kb_card_artifacts (card_id, workspace_id, epic_id, file_path, recorded_at)
VALUES ($1,$2,$3,$4,$5)
ON CONFLICT (card_id, workspace_id, file_path) DO NOTHING`
	for _, fp := range filePaths {
		if _, err := r.pool.Exec(ctx, q, cardID, r.workspaceID, epicID, fp, recordedAt); err != nil {
			return fmt.Errorf("agentcontext.pg: record artifact card=%q file=%q: %w", cardID, fp, err)
		}
	}
	return nil
}

// ListByCard returns every file path recorded for cardID, ordered for
// determinism.
func (r *PgArtifactLedgerRepo) ListByCard(ctx context.Context, cardID string) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT file_path FROM kb_card_artifacts WHERE card_id=$1 AND workspace_id=$2 ORDER BY file_path`,
		cardID, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("agentcontext.pg: list artifacts by card=%q: %w", cardID, err)
	}
	defer rows.Close()
	return scanFilePaths(rows)
}

// ListByEpic returns every file path recorded for any card under epicID,
// ordered for determinism (deduplicated — the same file may be touched by
// multiple cards of the epic).
func (r *PgArtifactLedgerRepo) ListByEpic(ctx context.Context, epicID string) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT file_path FROM kb_card_artifacts WHERE epic_id=$1 AND workspace_id=$2 ORDER BY file_path`,
		epicID, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("agentcontext.pg: list artifacts by epic=%q: %w", epicID, err)
	}
	defer rows.Close()
	return scanFilePaths(rows)
}

type fileRowScanner interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanFilePaths(rows fileRowScanner) ([]string, error) {
	paths := []string{}
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			return nil, fmt.Errorf("agentcontext.pg: scan file_path: %w", err)
		}
		paths = append(paths, fp)
	}
	return paths, rows.Err()
}
