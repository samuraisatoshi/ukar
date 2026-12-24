package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Compile-time assertion — PgDeployPipelineRepo must satisfy deploy.PipelineRepo.
var _ deploy.PipelineRepo = (*PgDeployPipelineRepo)(nil)

// PgDeployPipelineRepo is the pgx/v5 adapter for deploy.PipelineRepo. Pipeline
// rows live in deploy_pipelines; their ordered event history lives in
// deploy_pipeline_events. Save uses a transaction that upserts the pipeline row
// then replaces all events for that pipeline. The repo is workspace-scoped at
// construction. All SQL is fully parameterised (OWASP).
type PgDeployPipelineRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgDeployPipelineRepo returns a pipeline repo bound to workspaceID and backed
// by pool. The caller owns the pool lifetime.
func NewPgDeployPipelineRepo(pool *pgxpool.Pool, workspaceID string) *PgDeployPipelineRepo {
	return &PgDeployPipelineRepo{pool: pool, workspaceID: workspaceID}
}

// SavePipeline upserts the pipeline row and replaces its event history, all in a
// single transaction.
func (r *PgDeployPipelineRepo) SavePipeline(ctx context.Context, p deploy.Pipeline) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_deploy_pipeline_repo: begin save id=%q: %w", p.ID, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	const upsertPipeline = `
INSERT INTO deploy_pipelines
    (id, workspace_id, service, env, status, stage, version, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,now(),now())
ON CONFLICT (id) DO UPDATE SET
    status=EXCLUDED.status,
    stage=EXCLUDED.stage,
    version=EXCLUDED.version,
    updated_at=now()`

	if _, err := tx.Exec(ctx, upsertPipeline,
		p.ID, r.workspaceID, p.Service, string(p.Env),
		string(p.Status), string(p.Stage), p.Version,
	); err != nil {
		return fmt.Errorf("pg_deploy_pipeline_repo: upsert id=%q: %w", p.ID, err)
	}

	// Replace events for this pipeline.
	if _, err := tx.Exec(ctx,
		`DELETE FROM deploy_pipeline_events WHERE pipeline_id=$1`, p.ID,
	); err != nil {
		return fmt.Errorf("pg_deploy_pipeline_repo: clear events id=%q: %w", p.ID, err)
	}

	for i, ev := range p.History {
		const insertEvent = `
INSERT INTO deploy_pipeline_events (pipeline_id, seq, status, stage, note, at)
VALUES ($1,$2,$3,$4,$5,$6)`
		if _, err := tx.Exec(ctx, insertEvent,
			p.ID, i, string(ev.Status), string(ev.Stage), ev.Note, ev.At.UTC(),
		); err != nil {
			return fmt.Errorf("pg_deploy_pipeline_repo: insert event id=%q seq=%d: %w", p.ID, i, err)
		}
	}

	return tx.Commit(ctx)
}

// GetPipeline returns the pipeline and its full event history, or
// deploy.ErrNotFound when absent.
func (r *PgDeployPipelineRepo) GetPipeline(ctx context.Context, id string) (deploy.Pipeline, error) {
	const q = `
SELECT id, service, env, status, stage, version
FROM deploy_pipelines WHERE id=$1 AND workspace_id=$2`

	p, err := scanPipeline(r.pool.QueryRow(ctx, q, id, r.workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return deploy.Pipeline{}, deploy.ErrNotFound
	}
	if err != nil {
		return deploy.Pipeline{}, fmt.Errorf("pg_deploy_pipeline_repo: get id=%q: %w", id, err)
	}
	if err := r.hydrateHistory(ctx, &p); err != nil {
		return deploy.Pipeline{}, err
	}
	return p, nil
}

// ListByService returns all pipeline runs for the given service ordered by
// created_at descending (most recent first), with history hydrated.
func (r *PgDeployPipelineRepo) ListByService(ctx context.Context, service string) ([]deploy.Pipeline, error) {
	const q = `
SELECT id, service, env, status, stage, version
FROM deploy_pipelines
WHERE workspace_id=$1 AND service=$2
ORDER BY created_at DESC`

	rows, err := r.pool.Query(ctx, q, r.workspaceID, service)
	if err != nil {
		return nil, fmt.Errorf("pg_deploy_pipeline_repo: list service=%q: %w", service, err)
	}
	pipelines := make([]deploy.Pipeline, 0)
	for rows.Next() {
		p, err := scanPipeline(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("pg_deploy_pipeline_repo: scan service=%q: %w", service, err)
		}
		pipelines = append(pipelines, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_deploy_pipeline_repo: rows service=%q: %w", service, err)
	}
	for i := range pipelines {
		if err := r.hydrateHistory(ctx, &pipelines[i]); err != nil {
			return nil, err
		}
	}
	return pipelines, nil
}

// hydrateHistory loads events ordered by seq and appends them to p.History.
func (r *PgDeployPipelineRepo) hydrateHistory(ctx context.Context, p *deploy.Pipeline) error {
	const q = `
SELECT status, stage, note, at
FROM deploy_pipeline_events
WHERE pipeline_id=$1
ORDER BY seq`

	rows, err := r.pool.Query(ctx, q, p.ID)
	if err != nil {
		return fmt.Errorf("pg_deploy_pipeline_repo: load events id=%q: %w", p.ID, err)
	}
	defer rows.Close()
	p.History = make([]deploy.PipelineEvent, 0)
	for rows.Next() {
		var (
			ev              deploy.PipelineEvent
			status, stage   string
			at              time.Time
		)
		if err := rows.Scan(&status, &stage, &ev.Note, &at); err != nil {
			return fmt.Errorf("pg_deploy_pipeline_repo: scan event id=%q: %w", p.ID, err)
		}
		ev.Status = deploy.PipelineStatus(status)
		ev.Stage = deploy.Stage(stage)
		ev.At = at.UTC()
		p.History = append(p.History, ev)
	}
	return rows.Err()
}

// scanPipeline reads one pipeline row (without events) from a rowScanner.
func scanPipeline(s rowScanner) (deploy.Pipeline, error) {
	var (
		p             deploy.Pipeline
		status, stage string
		env           string
	)
	if err := s.Scan(&p.ID, &p.Service, &env, &status, &stage, &p.Version); err != nil {
		return deploy.Pipeline{}, err
	}
	p.Env = deploy.Env(env)
	p.Status = deploy.PipelineStatus(status)
	p.Stage = deploy.Stage(stage)
	return p, nil
}
