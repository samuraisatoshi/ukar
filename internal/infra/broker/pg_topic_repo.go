// Package broker holds Postgres adapters for the broker bounded context.
package broker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// PgTopicRepo is the PostgreSQL implementation of appbroker.TopicRepo.
// It persists TopicConfig so the EventBus can restore registered topics after restart.
type PgTopicRepo struct {
	pool *pgxpool.Pool
}

// Compile-time interface compliance check.
var _ appbroker.TopicRepo = (*PgTopicRepo)(nil)

// NewPgTopicRepo constructs a PgTopicRepo backed by the given pool.
// Migration 0046_broker_topics must be applied before use.
func NewPgTopicRepo(pool *pgxpool.Pool) *PgTopicRepo {
	return &PgTopicRepo{pool: pool}
}

// Save persists a new Topic. Fails with a unique-constraint error if id already exists.
func (r *PgTopicRepo) Save(ctx context.Context, t *domain.Topic) error {
	cfg := t.Config()
	const q = `
		INSERT INTO broker_topics
		            (id, workspace_id, status, replay_window_ns, max_payload_bytes, dlq_depth_limit, created_at)
		     VALUES ($1, $2,          $3,     $4,               $5,               $6,              $7)`
	if _, err := r.pool.Exec(ctx, q,
		t.ID(), t.WorkspaceID(), string(t.Status()),
		cfg.ReplayWindow.Nanoseconds(), cfg.MaxPayloadBytes, cfg.DLQDepthLimit,
		t.CreatedAt(),
	); err != nil {
		return fmt.Errorf("broker.pg_topic: save %q: %w", t.ID(), err)
	}
	return nil
}

// Get retrieves a Topic by id. Returns appbroker.ErrTopicNotFound if absent.
func (r *PgTopicRepo) Get(ctx context.Context, id string) (*domain.Topic, error) {
	const q = `
		SELECT id, workspace_id, status, replay_window_ns, max_payload_bytes, dlq_depth_limit, created_at
		  FROM broker_topics
		 WHERE id = $1`
	row := r.pool.QueryRow(ctx, q, id)
	t, err := scanTopic(row)
	if err != nil {
		return nil, fmt.Errorf("broker.pg_topic: get %q: %w", id, err)
	}
	return t, nil
}

// ListActive returns all active topics for workspaceID ordered by created_at ascending.
func (r *PgTopicRepo) ListActive(ctx context.Context, workspaceID string) ([]*domain.Topic, error) {
	const q = `
		SELECT id, workspace_id, status, replay_window_ns, max_payload_bytes, dlq_depth_limit, created_at
		  FROM broker_topics
		 WHERE workspace_id = $1 AND status = 'active'
		 ORDER BY created_at ASC`
	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("broker.pg_topic: list active: %w", err)
	}
	defer rows.Close()

	var topics []*domain.Topic
	for rows.Next() {
		t, scanErr := scanTopic(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("broker.pg_topic: list active scan: %w", scanErr)
		}
		topics = append(topics, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("broker.pg_topic: list active rows: %w", err)
	}
	return topics, nil
}

// UpdateStatus persists a topic status change.
func (r *PgTopicRepo) UpdateStatus(ctx context.Context, id string, status domain.TopicStatus) error {
	const q = `UPDATE broker_topics SET status = $2 WHERE id = $1`
	if _, err := r.pool.Exec(ctx, q, id, string(status)); err != nil {
		return fmt.Errorf("broker.pg_topic: update status %q: %w", id, err)
	}
	return nil
}

// rowScanner abstracts pgx.Row and pgx.Rows scan methods.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanTopic(row rowScanner) (*domain.Topic, error) {
	var (
		id, workspaceID, statusStr string
		replayWindowNs             int64
		maxPayloadBytes            int
		dlqDepthLimit              int
		createdAt                  time.Time
	)
	if err := row.Scan(
		&id, &workspaceID, &statusStr,
		&replayWindowNs, &maxPayloadBytes, &dlqDepthLimit,
		&createdAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appbroker.ErrTopicNotFound
		}
		return nil, fmt.Errorf("scan: %w", err)
	}
	cfg := domain.TopicConfig{
		ReplayWindow:    time.Duration(replayWindowNs),
		MaxPayloadBytes: maxPayloadBytes,
		DLQDepthLimit:   dlqDepthLimit,
	}
	return domain.RehydrateTopic(id, workspaceID, cfg, domain.TopicStatus(statusStr), createdAt), nil
}
