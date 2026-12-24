// Package sessionqa holds the PostgreSQL implementation of the session-qa
// persistence port.
package sessionqa

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
)

const createTableSQL = `
CREATE TABLE IF NOT EXISTS qa_items (
	id           BIGSERIAL    PRIMARY KEY,
	channel      TEXT         NOT NULL,
	entry_id     TEXT         NOT NULL,
	question     TEXT         NOT NULL DEFAULT '',
	answer       TEXT         NOT NULL DEFAULT '',
	decision     TEXT         NOT NULL DEFAULT '',
	status       TEXT         NOT NULL DEFAULT 'open',
	target_agent TEXT         NOT NULL DEFAULT '',
	asked_by     TEXT         NOT NULL DEFAULT '',
	answered_by  TEXT         NOT NULL DEFAULT '',
	decided_by   TEXT         NOT NULL DEFAULT '',
	file_refs    TEXT[]       NOT NULL DEFAULT '{}',
	created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
	updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
	UNIQUE (channel, entry_id)
);
CREATE INDEX IF NOT EXISTS idx_qa_items_channel ON qa_items (channel);
CREATE INDEX IF NOT EXISTS idx_qa_items_status  ON qa_items (channel, status);
`

// PgRepository is the PostgreSQL implementation of sessionqa.QARepository.
type PgRepository struct {
	pool *pgxpool.Pool
}

// NewPgRepository creates and migrates the qa_items table, then returns the repo.
func NewPgRepository(ctx context.Context, pool *pgxpool.Pool) (*PgRepository, error) {
	if _, err := pool.Exec(ctx, createTableSQL); err != nil {
		return nil, fmt.Errorf("sessionqa: migrate: %w", err)
	}
	return &PgRepository{pool: pool}, nil
}

// Save inserts a new QAItem and returns it with the assigned ID.
func (r *PgRepository) Save(ctx context.Context, item sessionqa.QAItem) (sessionqa.QAItem, error) {
	const q = `
		INSERT INTO qa_items
			(channel, entry_id, question, answer, decision, status,
			 target_agent, asked_by, answered_by, decided_by, file_refs, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING id`
	err := r.pool.QueryRow(ctx, q,
		item.Channel, item.EntryID, item.Question, item.Answer, item.Decision, item.Status,
		item.TargetAgent, item.AskedBy, item.AnsweredBy, item.DecidedBy, item.FileRefs,
		item.CreatedAt, item.UpdatedAt,
	).Scan(&item.ID)
	if err != nil {
		return sessionqa.QAItem{}, fmt.Errorf("sessionqa: save: %w", err)
	}
	return item, nil
}

// Update replaces mutable fields on an existing QAItem.
func (r *PgRepository) Update(ctx context.Context, item sessionqa.QAItem) (sessionqa.QAItem, error) {
	const q = `
		UPDATE qa_items
		SET    answer      = $3,
		       decision    = $4,
		       status      = $5,
		       answered_by = $6,
		       decided_by  = $7,
		       file_refs   = $8,
		       updated_at  = $9
		WHERE  channel = $1 AND entry_id = $2`
	ct, err := r.pool.Exec(ctx, q,
		item.Channel, item.EntryID,
		item.Answer, item.Decision, item.Status,
		item.AnsweredBy, item.DecidedBy, item.FileRefs, item.UpdatedAt,
	)
	if err != nil {
		return sessionqa.QAItem{}, fmt.Errorf("sessionqa: update: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return sessionqa.QAItem{}, fmt.Errorf("sessionqa: entry not found: %s/%s", item.Channel, item.EntryID)
	}
	return item, nil
}

// GetByEntryID returns a QAItem by channel and entry ID.
func (r *PgRepository) GetByEntryID(ctx context.Context, channel, entryID string) (sessionqa.QAItem, error) {
	const q = `
		SELECT id, channel, entry_id, question, answer, decision, status,
		       target_agent, asked_by, answered_by, decided_by, file_refs, created_at, updated_at
		FROM   qa_items
		WHERE  channel = $1 AND entry_id = $2`
	var item sessionqa.QAItem
	err := r.pool.QueryRow(ctx, q, channel, entryID).Scan(
		&item.ID, &item.Channel, &item.EntryID, &item.Question, &item.Answer,
		&item.Decision, &item.Status, &item.TargetAgent, &item.AskedBy,
		&item.AnsweredBy, &item.DecidedBy, &item.FileRefs, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sessionqa.QAItem{}, fmt.Errorf("sessionqa: entry not found: %s/%s", channel, entryID)
	}
	if err != nil {
		return sessionqa.QAItem{}, fmt.Errorf("sessionqa: get: %w", err)
	}
	return item, nil
}

// List returns QAItems in a channel ordered by created_at asc.
func (r *PgRepository) List(ctx context.Context, channel, status string) ([]sessionqa.QAItem, error) {
	const q = `
		SELECT id, channel, entry_id, question, answer, decision, status,
		       target_agent, asked_by, answered_by, decided_by, file_refs, created_at, updated_at
		FROM   qa_items
		WHERE  channel = $1
		  AND  ($2 = '' OR status = $2)
		ORDER  BY created_at ASC`
	rows, err := r.pool.Query(ctx, q, channel, status)
	if err != nil {
		return nil, fmt.Errorf("sessionqa: list: %w", err)
	}
	defer rows.Close()
	var out []sessionqa.QAItem
	for rows.Next() {
		var item sessionqa.QAItem
		if err := rows.Scan(
			&item.ID, &item.Channel, &item.EntryID, &item.Question, &item.Answer,
			&item.Decision, &item.Status, &item.TargetAgent, &item.AskedBy,
			&item.AnsweredBy, &item.DecidedBy, &item.FileRefs, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("sessionqa: list scan: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// CountByChannel returns the total number of items in a channel.
func (r *PgRepository) CountByChannel(ctx context.Context, channel string) (int64, error) {
	const q = `SELECT COUNT(*) FROM qa_items WHERE channel = $1`
	var count int64
	if err := r.pool.QueryRow(ctx, q, channel).Scan(&count); err != nil {
		return 0, fmt.Errorf("sessionqa: count: %w", err)
	}
	return count, nil
}
