package postgres

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ usermodel.Store = (*PgUserModelStore)(nil)

// PgUserModelStore implements usermodel.Store using pgxpool. q is normally
// pool itself; WithTopicLock swaps it to a live pgx.Tx for the duration of
// the locked reconciliation window — the same q-swapping idiom
// PgICGStore.RunInSnapshotTx uses (see icg_store.go), adapted for a write
// lock instead of a read-only snapshot.
type PgUserModelStore struct {
	pool *pgxpool.Pool
	q    pgQuerier
}

// NewPgUserModelStore builds a PgUserModelStore backed by pool.
func NewPgUserModelStore(pool *pgxpool.Pool) *PgUserModelStore {
	return &PgUserModelStore{pool: pool, q: pool}
}

// Append persists a new observation row. It never touches an existing row —
// there is no UPDATE/DELETE path here, only INSERT.
func (s *PgUserModelStore) Append(ctx context.Context, o usermodel.Observation) (usermodel.Observation, error) {
	_, err := s.q.Exec(ctx, `
		INSERT INTO usermodel_observations
			(id, workspace_id, host_id, type, topic, claim, evidence, confidence, superseded, supersedes_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`,
		o.ID, nullableText(o.WorkspaceID), o.HostID, string(o.Type), o.Topic,
		o.Claim, o.Evidence, o.Confidence, o.Superseded, nullableText(o.SupersedesID), o.CreatedAt,
	)
	if err != nil {
		return usermodel.Observation{}, fmt.Errorf("usermodel store: append: %w", err)
	}
	return o, nil
}

// ListActive returns every non-superseded observation in the exact
// (workspaceID, topic) partition. `IS NOT DISTINCT FROM` gives NULL-safe
// equality on workspace_id so workspaceID == "" (global) matches only NULL
// rows, never a specific workspace's rows.
func (s *PgUserModelStore) ListActive(ctx context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id, workspace_id, host_id, type, topic, claim, evidence, confidence, superseded, supersedes_id, created_at
		FROM usermodel_observations
		WHERE topic = $1 AND workspace_id IS NOT DISTINCT FROM $2 AND NOT superseded
	`, topic, nullableText(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("usermodel store: list active: %w", err)
	}
	defer rows.Close()

	var out []usermodel.Observation
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ListHistory returns every observation (active and superseded alike) in the
// exact (workspaceID, topic) partition, oldest first — the full audit trail,
// as opposed to ListActive's current-state view.
func (s *PgUserModelStore) ListHistory(ctx context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id, workspace_id, host_id, type, topic, claim, evidence, confidence, superseded, supersedes_id, created_at
		FROM usermodel_observations
		WHERE topic = $1 AND workspace_id IS NOT DISTINCT FROM $2
		ORDER BY created_at ASC
	`, topic, nullableText(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("usermodel store: list history: %w", err)
	}
	defer rows.Close()

	var out []usermodel.Observation
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Supersede flips superseded/supersedes_id on the row identified by id. No
// other column is ever written by this method, and no row is ever deleted.
func (s *PgUserModelStore) Supersede(ctx context.Context, id, winnerID string) error {
	tag, err := s.q.Exec(ctx, `
		UPDATE usermodel_observations SET superseded = TRUE, supersedes_id = $2 WHERE id = $1
	`, id, winnerID)
	if err != nil {
		return fmt.Errorf("usermodel store: supersede: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return usermodel.ErrObservationNotFound
	}
	return nil
}

// WithTopicLock begins a transaction, takes a `SELECT ... FOR UPDATE` lock
// over every active row in the (workspaceID, topic) partition, then runs fn
// against a store scoped to that transaction. Two concurrent Reconcile calls
// for the same partition serialize on the row lock; different topics or
// different workspaces (including the NULL/global partition) never contend,
// since the lock's WHERE clause is scoped to that exact pair.
func (s *PgUserModelStore) WithTopicLock(ctx context.Context, workspaceID, topic string, fn func(ctx context.Context, txStore usermodel.Store) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("usermodel store: begin tx: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		SELECT id FROM usermodel_observations
		WHERE topic = $1 AND workspace_id IS NOT DISTINCT FROM $2 AND NOT superseded
		FOR UPDATE
	`, topic, nullableText(workspaceID)); err != nil {
		_ = tx.Rollback(ctx)
		return fmt.Errorf("usermodel store: lock partition: %w", err)
	}

	txStore := &PgUserModelStore{pool: s.pool, q: tx}
	if err := fn(ctx, txStore); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("usermodel store: commit tx: %w", err)
	}
	return nil
}

// scanObservation reads one Observation from a pgx row scanner (rowScanner
// is satisfied by both pgx.Row and pgx.Rows; declared once in
// pg_entity_repo.go and shared across every store in this package).
func scanObservation(row rowScanner) (usermodel.Observation, error) {
	var o usermodel.Observation
	var workspaceID, supersedesID *string
	var obsType string
	if err := row.Scan(
		&o.ID, &workspaceID, &o.HostID, &obsType, &o.Topic,
		&o.Claim, &o.Evidence, &o.Confidence, &o.Superseded, &supersedesID, &o.CreatedAt,
	); err != nil {
		return usermodel.Observation{}, fmt.Errorf("usermodel store: scan: %w", err)
	}
	o.Type = usermodel.ObservationType(obsType)
	if workspaceID != nil {
		o.WorkspaceID = *workspaceID
	}
	if supersedesID != nil {
		o.SupersedesID = *supersedesID
	}
	return o, nil
}

// nullableText (declared once in audit_repo.go, shared package-wide) maps
// the domain's "" (unset/global) to a real SQL NULL, so
// `workspace_id IS NOT DISTINCT FROM $2` and index scans on workspace_id
// treat "global" as NULL rather than as the empty-string value.
