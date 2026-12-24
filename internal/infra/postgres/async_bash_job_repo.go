package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/pty"
)

type AsyncBashJobRepo struct{ pool *pgxpool.Pool }

func NewAsyncBashJobRepo(pool *pgxpool.Pool) *AsyncBashJobRepo { return &AsyncBashJobRepo{pool: pool} }

const asyncBashCols = `job_id,workspace_id,command,env,workdir,status,pid,log_path,exit_code,started_at,finished_at,expires_at`

func (r *AsyncBashJobRepo) Save(job pty.AsyncBashJob) error {
	_, err := r.pool.Exec(context.Background(),
		`INSERT INTO async_bash_jobs (job_id,workspace_id,command,env,workdir,status,pid,log_path,exit_code,started_at,finished_at,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		job.JobID, job.WorkspaceID, job.Command, job.Env, job.Workdir,
		string(job.Status), job.PID, job.LogPath, job.ExitCode,
		job.StartedAt, job.FinishedAt, job.ExpiresAt)
	return err
}

func (r *AsyncBashJobRepo) FindByID(jobID string) (pty.AsyncBashJob, error) {
	row := r.pool.QueryRow(context.Background(),
		`SELECT `+asyncBashCols+` FROM async_bash_jobs WHERE job_id=$1`, jobID)
	return scanAsyncJob(row)
}

func (r *AsyncBashJobRepo) UpdateStatus(jobID string, status pty.AsyncJobStatus, exitCode *int, finishedAt *time.Time) error {
	_, err := r.pool.Exec(context.Background(),
		`UPDATE async_bash_jobs SET status=$1,exit_code=$2,finished_at=$3 WHERE job_id=$4`,
		string(status), exitCode, finishedAt, jobID)
	return err
}

func (r *AsyncBashJobRepo) UpdatePID(jobID string, pid int) error {
	_, err := r.pool.Exec(context.Background(),
		`UPDATE async_bash_jobs SET pid=$1 WHERE job_id=$2`, pid, jobID)
	return err
}

func (r *AsyncBashJobRepo) ListByWorkspace(workspaceID string, limit int) ([]pty.AsyncBashJob, error) {
	rows, err := r.pool.Query(context.Background(),
		`SELECT `+asyncBashCols+` FROM async_bash_jobs WHERE workspace_id=$1 ORDER BY started_at DESC LIMIT $2`,
		workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []pty.AsyncBashJob
	for rows.Next() {
		j, err := scanAsyncJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (r *AsyncBashJobRepo) DeleteExpired() (int64, error) {
	res, err := r.pool.Exec(context.Background(), `DELETE FROM async_bash_jobs WHERE expires_at < now()`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected(), nil
}

type asyncJobScanner interface {
	Scan(dest ...any) error
}

func scanAsyncJob(s asyncJobScanner) (pty.AsyncBashJob, error) {
	var j pty.AsyncBashJob
	var status string
	err := s.Scan(&j.JobID, &j.WorkspaceID, &j.Command, &j.Env, &j.Workdir,
		&status, &j.PID, &j.LogPath, &j.ExitCode,
		&j.StartedAt, &j.FinishedAt, &j.ExpiresAt)
	if err == pgx.ErrNoRows {
		return pty.AsyncBashJob{}, fmt.Errorf("%w", pty.ErrAsyncJobNotFound)
	}
	if err != nil {
		return pty.AsyncBashJob{}, err
	}
	j.Status = pty.AsyncJobStatus(status)
	return j, nil
}
