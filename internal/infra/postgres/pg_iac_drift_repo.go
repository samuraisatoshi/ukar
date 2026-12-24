package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// Compile-time assertion — PgIaCDriftRepo must satisfy the DriftRepo port.
var _ iac.DriftRepo = (*PgIaCDriftRepo)(nil)

// PgIaCDriftRepo is the pgx/v5 adapter for iac.DriftRepo backed by the
// iac_drift table. It is scoped to a single workspace supplied at construction.
//
// Save inserts all Drift entries from a DriftReport in a single transaction,
// stamping every row with the same detected_at timestamp so the report can be
// reconstructed atomically by Latest.
//
// Latest queries the maximum detected_at for the workspace+domain pair and
// returns all rows matching that timestamp, reconstructing the DriftReport.
//
// All SQL is fully parameterised (no user-data string concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgIaCDriftRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgIaCDriftRepo returns a drift repo bound to workspaceID backed by pool.
// The caller owns the pool lifetime.
func NewPgIaCDriftRepo(pool *pgxpool.Pool, workspaceID string) *PgIaCDriftRepo {
	return &PgIaCDriftRepo{pool: pool, workspaceID: workspaceID}
}

// ---------------------------------------------------------------------------
// DriftRepo
// ---------------------------------------------------------------------------

// Save persists all drifts in report for the named domain. All rows in a single
// Save call share the same detected_at value so Latest can reconstruct the
// report as a unit. A report with no drifts is a no-op.
func (r *PgIaCDriftRepo) Save(ctx context.Context, domain string, report iac.DriftReport) error {
	if len(report.Drifts) == 0 {
		return nil
	}

	detectedAt := time.Now().UTC()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_iac_drift_repo: begin save domain=%q: %w", domain, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	const q = `
INSERT INTO iac_drift
    (workspace_id, domain, resource, kind, field, want, got, detected_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`

	for _, d := range report.Drifts {
		if _, err := tx.Exec(ctx, q,
			r.workspaceID, domain, d.Resource, string(d.Kind), d.Field, d.Want, d.Got, detectedAt,
		); err != nil {
			return fmt.Errorf("pg_iac_drift_repo: insert drift domain=%q: %w", domain, err)
		}
	}
	return tx.Commit(ctx)
}

// Latest returns the most recently saved DriftReport for domain, or
// iac.ErrNotFound if no report has been saved for the workspace+domain pair.
//
// It determines the latest timestamp via MAX(detected_at) and then fetches all
// rows sharing that timestamp, ordered by primary key (insertion order).
func (r *PgIaCDriftRepo) Latest(ctx context.Context, domain string) (iac.DriftReport, error) {
	var latestAt *time.Time
	if err := r.pool.QueryRow(ctx,
		`SELECT MAX(detected_at) FROM iac_drift WHERE workspace_id=$1 AND domain=$2`,
		r.workspaceID, domain,
	).Scan(&latestAt); err != nil {
		return iac.DriftReport{}, fmt.Errorf("pg_iac_drift_repo: latest max domain=%q: %w", domain, err)
	}
	if latestAt == nil {
		return iac.DriftReport{}, iac.ErrNotFound
	}

	const q = `
SELECT domain, resource, kind, field, want, got
FROM   iac_drift
WHERE  workspace_id=$1 AND domain=$2 AND detected_at=$3
ORDER  BY id`

	rows, err := r.pool.Query(ctx, q, r.workspaceID, domain, *latestAt)
	if err != nil {
		return iac.DriftReport{}, fmt.Errorf("pg_iac_drift_repo: latest query domain=%q: %w", domain, err)
	}
	defer rows.Close()

	drifts := make([]iac.Drift, 0)
	for rows.Next() {
		var (
			d    iac.Drift
			kind string
		)
		if err := rows.Scan(&d.Domain, &d.Resource, &kind, &d.Field, &d.Want, &d.Got); err != nil {
			return iac.DriftReport{}, fmt.Errorf("pg_iac_drift_repo: scan drift domain=%q: %w", domain, err)
		}
		d.Kind = iac.DriftKind(kind)
		drifts = append(drifts, d)
	}
	if err := rows.Err(); err != nil {
		return iac.DriftReport{}, err
	}
	return iac.DriftReport{Drifts: drifts}, nil
}
