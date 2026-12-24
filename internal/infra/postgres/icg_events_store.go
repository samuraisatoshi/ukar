package postgres

import (
	"context"
	"encoding/json"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ icg.EventStore = (*PgICGEventsStore)(nil)

// eventListDefaultLimit caps an unbounded history query.
const eventListDefaultLimit = 100

// PgICGEventsStore implements icg.EventStore as an append-only audit trail.
type PgICGEventsStore struct{ pool *pgxpool.Pool }

func NewPgICGEventsStore(pool *pgxpool.Pool) *PgICGEventsStore { return &PgICGEventsStore{pool: pool} }

// AppendEvent inserts one immutable event and returns it with the DB-generated
// id and occurred_at populated.
func (s *PgICGEventsStore) AppendEvent(ctx context.Context, e icg.EntityEvent) (icg.EntityEvent, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO icg_entity_events (workspace_id, entity_id, edge_id, op, before, after, actor, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, occurred_at
	`,
		e.WorkspaceID, icgNullText(e.EntityID), icgNullText(e.EdgeID), string(e.Op),
		icgNullJSONB(e.Before), icgNullJSONB(e.After), e.Actor, e.Reason,
	).Scan(&e.ID, &e.OccurredAt)
	return e, err
}

// ListByEntity returns an entity's events within workspaceID, newest-first.
func (s *PgICGEventsStore) ListByEntity(ctx context.Context, workspaceID, entityID string, limit int) ([]icg.EntityEvent, error) {
	return s.listBy(ctx, "entity_id", workspaceID, entityID, limit)
}

// ListByEdge returns an edge's events within workspaceID, newest-first.
func (s *PgICGEventsStore) ListByEdge(ctx context.Context, workspaceID, edgeID string, limit int) ([]icg.EntityEvent, error) {
	return s.listBy(ctx, "edge_id", workspaceID, edgeID, limit)
}

// listBy scopes by workspace_id IN THE QUERY, before LIMIT applies — scoping
// after the fact (in Go, post-fetch) would silently under-return or return
// zero rows whenever a workspace's own history is thinner than limit within
// the unscoped top-N (CD-ICG-WORKSPACE-ID-MANDATORY).
func (s *PgICGEventsStore) listBy(ctx context.Context, column, workspaceID, value string, limit int) ([]icg.EntityEvent, error) {
	if limit <= 0 {
		limit = eventListDefaultLimit
	}
	// column is a fixed internal literal ("entity_id" | "edge_id"), never user input.
	query := `
		SELECT id, workspace_id, entity_id, edge_id, op, before, after, actor, reason, occurred_at
		FROM icg_entity_events WHERE workspace_id = $1 AND ` + column + ` = $2
		ORDER BY occurred_at DESC LIMIT $3`
	rows, err := s.pool.Query(ctx, query, workspaceID, value, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []icg.EntityEvent
	for rows.Next() {
		var (
			e                icg.EntityEvent
			entityID, edgeID *string
			before, after    []byte
			op               string
		)
		if err := rows.Scan(&e.ID, &e.WorkspaceID, &entityID, &edgeID, &op, &before, &after, &e.Actor, &e.Reason, &e.OccurredAt); err != nil {
			return nil, err
		}
		if entityID != nil {
			e.EntityID = *entityID
		}
		if edgeID != nil {
			e.EdgeID = *edgeID
		}
		e.Op = icg.EventOp(op)
		if len(before) > 0 {
			e.Before = json.RawMessage(before)
		}
		if len(after) > 0 {
			e.After = json.RawMessage(after)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// icgNullText maps an empty string to SQL NULL so nullable columns stay null.
func icgNullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// icgNullJSONB maps empty raw JSON to SQL NULL, otherwise a jsonb-castable string.
func icgNullJSONB(r json.RawMessage) any {
	if len(r) == 0 {
		return nil
	}
	return string(r)
}
