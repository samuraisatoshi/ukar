package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)


// PgDLQRepo is the PostgreSQL implementation of appbroker.DLQRepo.
//
// The broker_dlq table is append-only at the DB level (REVOKE UPDATE, DELETE
// FROM PUBLIC per migration 0047). The Delete method executes a hard DELETE
// and requires the connecting role to hold explicit DELETE privilege
// (e.g. the application owner role, not a read-only reader).
//
// The DLQRepo interface omits context parameters; this implementation uses
// context.Background() internally for Postgres calls.
type PgDLQRepo struct {
	pool        *pgxpool.Pool
	depthLimits map[string]int // DLQ topicID → depth limit (0 = unlimited)
}

// Compile-time interface compliance check.
var _ appbroker.DLQRepo = (*PgDLQRepo)(nil)

// NewPgDLQRepo constructs a PgDLQRepo. depthLimits maps DLQ topic IDs to their
// maximum retained entry count (0 = unlimited). Migration 0047_broker_dlq must be
// applied before use.
func NewPgDLQRepo(pool *pgxpool.Pool, depthLimits map[string]int) *PgDLQRepo {
	limits := make(map[string]int, len(depthLimits))
	for k, v := range depthLimits {
		limits[k] = v
	}
	return &PgDLQRepo{pool: pool, depthLimits: limits}
}


// Append stores a DeadLetter entry. Returns appbroker.ErrDLQFull when the
// DLQDepthLimit for the entry's topic is exceeded.
// When a limit is configured, the check-and-insert runs inside a transaction
// guarded by pg_advisory_xact_lock to eliminate the TOCTOU race.
func (r *PgDLQRepo) Append(dl *domain.DeadLetter) error {
	ctx := context.Background()
	topicID := dl.TopicID()
	limit := r.depthLimits[topicID]

	if limit == 0 {
		return r.insertDL(ctx, nil, dl)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("broker.pg_dlq: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Serialize concurrent appends for the same topic to prevent TOCTOU.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", topicID); err != nil {
		return fmt.Errorf("broker.pg_dlq: advisory lock: %w", err)
	}

	count, err := r.countInTx(ctx, tx, topicID)
	if err != nil {
		return err
	}
	if count >= limit {
		return appbroker.ErrDLQFull
	}

	if err := r.insertDL(ctx, tx, dl); err != nil {
		return err
	}
	return tx.Commit(ctx)
}


// List returns all non-expired dead letters for topicID, ordered by created_at.
func (r *PgDLQRepo) List(topicID string) ([]*domain.DeadLetter, error) {
	ctx := context.Background()
	const q = `
		SELECT id, topic_id, msg_id, topic_name, payload, headers, seq, occurred_at, reason, attempts, expires_at, created_at
		  FROM broker_dlq
		 WHERE topic_id = $1 AND expires_at > NOW()
		 ORDER BY created_at ASC`
	rows, err := r.pool.Query(ctx, q, topicID)
	if err != nil {
		return nil, fmt.Errorf("broker.pg_dlq: list %q: %w", topicID, err)
	}
	defer rows.Close()

	var entries []*domain.DeadLetter
	for rows.Next() {
		dl, scanErr := scanDeadLetter(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("broker.pg_dlq: list scan: %w", scanErr)
		}
		entries = append(entries, dl)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("broker.pg_dlq: list rows: %w", err)
	}
	return entries, nil
}

// Delete removes a dead letter by ID. Requires DELETE privilege on broker_dlq
// (not granted to PUBLIC per migration 0047 — the connecting role must hold it explicitly).
func (r *PgDLQRepo) Delete(id string) error {
	ctx := context.Background()
	const q = `DELETE FROM broker_dlq WHERE id = $1`
	if _, err := r.pool.Exec(ctx, q, id); err != nil {
		return fmt.Errorf("broker.pg_dlq: delete %q: %w", id, err)
	}
	return nil
}

func (r *PgDLQRepo) countInTx(ctx context.Context, tx pgx.Tx, topicID string) (int, error) {
	const q = `SELECT count(*) FROM broker_dlq WHERE topic_id = $1 AND expires_at > NOW()`
	var n int
	if err := tx.QueryRow(ctx, q, topicID).Scan(&n); err != nil {
		return 0, fmt.Errorf("broker.pg_dlq: count %q: %w", topicID, err)
	}
	return n, nil
}

func (r *PgDLQRepo) insertDL(ctx context.Context, tx pgx.Tx, dl *domain.DeadLetter) error {
	headers, err := json.Marshal(dl.Message().Headers())
	if err != nil {
		return fmt.Errorf("broker.pg_dlq: marshal headers: %w", err)
	}
	msg := dl.Message()
	const q = `
		INSERT INTO broker_dlq
		            (id, topic_id, msg_id, topic_name, payload, headers, seq, occurred_at, reason, attempts, expires_at, created_at)
		     VALUES ($1, $2,       $3,     $4,         $5,      $6,      $7,  $8,          $9,     $10,      $11,       $12)`
	args := []any{
		dl.ID(), dl.TopicID(), msg.ID(), msg.TopicName(),
		msg.Payload(), headers, msg.Seq(), msg.OccurredAt(),
		dl.Reason(), dl.Attempts(), dl.ExpiresAt(), dl.CreatedAt(),
	}
	var execErr error
	if tx != nil {
		_, execErr = tx.Exec(ctx, q, args...)
	} else {
		_, execErr = r.pool.Exec(ctx, q, args...)
	}
	if execErr != nil {
		return fmt.Errorf("broker.pg_dlq: append %q: %w", dl.ID(), execErr)
	}
	return nil
}



func scanDeadLetter(row rowScanner) (*domain.DeadLetter, error) {
	var (
		id, topicID, msgID, topicName, reason string
		payload                                []byte
		headersJSON                            []byte
		seq                                    uint64
		occurredAt, expiresAt, createdAt       time.Time
		attempts                               int
	)
	if err := row.Scan(
		&id, &topicID, &msgID, &topicName,
		&payload, &headersJSON, &seq, &occurredAt,
		&reason, &attempts, &expiresAt, &createdAt,
	); err != nil {
		return nil, fmt.Errorf("scan: %w", err)
	}

	var headers map[string]string
	if len(headersJSON) > 0 {
		if err := json.Unmarshal(headersJSON, &headers); err != nil {
			return nil, fmt.Errorf("unmarshal headers: %w", err)
		}
	}

	msg, err := domain.NewMessage(msgID, topicName, payload, headers, seq, occurredAt)
	if err != nil {
		return nil, fmt.Errorf("rehydrate message: %w", err)
	}

	return domain.RehydrateDeadLetter(id, topicID, msg, reason, attempts, expiresAt, createdAt), nil
}
