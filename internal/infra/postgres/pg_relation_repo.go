package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Compile-time assertions — PgRelationRepo must satisfy all relation ports.
var (
	_ domainmap.RelationReader  = (*PgRelationRepo)(nil)
	_ domainmap.RelationWriter  = (*PgRelationRepo)(nil)
	_ domainmap.RelationQuerier = (*PgRelationRepo)(nil)
	_ domainmap.RelationGraph   = (*PgRelationRepo)(nil)
)

// PgRelationRepo is the pgx/v5 adapter for RelationReader, RelationWriter, and
// RelationQuerier ports of the domainmap bounded context.
//
// All SQL is fully parameterised; no user-supplied data is concatenated into
// SQL strings (OWASP injection prevention).
type PgRelationRepo struct {
	pool *pgxpool.Pool
}

// NewPgRelationRepo returns a PgRelationRepo backed by pool.
func NewPgRelationRepo(pool *pgxpool.Pool) *PgRelationRepo {
	return &PgRelationRepo{pool: pool}
}

// relationID derives a deterministic primary key from the four fields that
// uniquely identify a relation within a workspace. "|" is safe as a separator
// because Go FQNs use "/" and "." but never "|".
func relationID(workspaceID, from, to string, kind domainmap.RelationKind) string {
	return workspaceID + "|" + from + "|" + to + "|" + string(kind)
}

// ---------------------------------------------------------------------------
// RelationWriter
// ---------------------------------------------------------------------------

// Save upserts a Relation. The primary key is derived deterministically from
// (WorkspaceID, From, To, Kind) so repeated calls for the same logical edge
// perform an update, not an insert. Returns an error when Relation.WorkspaceID
// is empty — it is required to scope the relation to a workspace.
func (r *PgRelationRepo) Save(ctx context.Context, rel domainmap.Relation) error {
	if rel.WorkspaceID == "" {
		return fmt.Errorf("pg_relation_repo: save: Relation.WorkspaceID must not be empty")
	}

	meta, err := marshalMetadata(rel.Metadata)
	if err != nil {
		return fmt.Errorf("pg_relation_repo: marshal metadata from=%q: %w", rel.From, err)
	}

	id := relationID(rel.WorkspaceID, rel.From, rel.To, rel.Kind)

	const q = `
INSERT INTO dm_relations (id, workspace_id, from_fqn, to_fqn, kind, confidence, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO UPDATE SET
    confidence = EXCLUDED.confidence,
    metadata   = EXCLUDED.metadata`

	if _, err := r.pool.Exec(ctx, q,
		id, rel.WorkspaceID, rel.From, rel.To,
		string(rel.Kind), rel.Confidence, meta,
	); err != nil {
		return fmt.Errorf("pg_relation_repo: save from=%q to=%q: %w", rel.From, rel.To, err)
	}
	return nil
}

// Delete removes all relations matching (from_fqn, to_fqn, kind) across ALL
// workspaces. This is a consequence of the domain port signature, which carries
// no workspace parameter for Delete. Use DeleteAll to remove all relations for a
// specific workspace.
func (r *PgRelationRepo) Delete(ctx context.Context, from, to string, kind domainmap.RelationKind) error {
	const q = `DELETE FROM dm_relations WHERE from_fqn = $1 AND to_fqn = $2 AND kind = $3`
	if _, err := r.pool.Exec(ctx, q, from, to, string(kind)); err != nil {
		return fmt.Errorf("pg_relation_repo: delete from=%q to=%q kind=%q: %w", from, to, kind, err)
	}
	return nil
}

// DeleteAll removes every relation belonging to workspaceID.
func (r *PgRelationRepo) DeleteAll(ctx context.Context, workspaceID string) error {
	const q = `DELETE FROM dm_relations WHERE workspace_id = $1`
	if _, err := r.pool.Exec(ctx, q, workspaceID); err != nil {
		return fmt.Errorf("pg_relation_repo: delete_all ws=%q: %w", workspaceID, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// RelationReader
// ---------------------------------------------------------------------------

// Get retrieves a Relation by (from_fqn, to_fqn, kind). Because the domain
// port carries no workspaceID, this query spans all workspaces and returns the
// first matching row. Returns domainmap.ErrNotFound when no row matches.
func (r *PgRelationRepo) Get(ctx context.Context, from, to string, kind domainmap.RelationKind) (domainmap.Relation, error) {
	const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  from_fqn = $1 AND to_fqn = $2 AND kind = $3
LIMIT  1`

	rel, err := scanRelation(r.pool.QueryRow(ctx, q, from, to, string(kind)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domainmap.Relation{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.Relation{}, fmt.Errorf("pg_relation_repo: get from=%q to=%q: %w", from, to, err)
	}
	return rel, nil
}

// List returns all Relation records for workspaceID, ordered by from_fqn then to_fqn.
// Returns a non-nil empty slice when no relations exist.
func (r *PgRelationRepo) List(ctx context.Context, workspaceID string) ([]domainmap.Relation, error) {
	const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  workspace_id = $1
ORDER  BY from_fqn, to_fqn`
	return r.runRelationQuery(ctx, q, workspaceID)
}

// ---------------------------------------------------------------------------
// RelationQuerier — v1 pragmatic filter
// ---------------------------------------------------------------------------

// Query implements RelationQuerier with the v1 filter contract below.
//
// # Query v1 contract
//
// Supported syntax (case-sensitive):
//   - ""             — returns all relations for the workspace (equivalent to List)
//   - "kind:<value>" — filters by relation kind; value is the RelationKind string
//     e.g. "kind:calls", "kind:implements"
//   - "from:<fqn>"   — exact match on from_fqn
//   - "to:<fqn>"     — exact match on to_fqn
//   - "<substring>"  — substring match on from_fqn OR to_fqn (LIKE %…%)
//
// Boolean operators and multi-predicate queries are not supported in v1.
func (r *PgRelationRepo) Query(ctx context.Context, workspaceID, query string) ([]domainmap.Relation, error) {
	switch {
	case query == "":
		return r.List(ctx, workspaceID)
	case strings.HasPrefix(query, "kind:"):
		kind := strings.TrimPrefix(query, "kind:")
		const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  workspace_id = $1 AND kind = $2
ORDER  BY from_fqn, to_fqn`
		return r.runRelationQuery(ctx, q, workspaceID, kind)
	case strings.HasPrefix(query, "from:"):
		from := strings.TrimPrefix(query, "from:")
		const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  workspace_id = $1 AND from_fqn = $2
ORDER  BY to_fqn`
		return r.runRelationQuery(ctx, q, workspaceID, from)
	case strings.HasPrefix(query, "to:"):
		to := strings.TrimPrefix(query, "to:")
		const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  workspace_id = $1 AND to_fqn = $2
ORDER  BY from_fqn`
		return r.runRelationQuery(ctx, q, workspaceID, to)
	default:
		const q = `
SELECT workspace_id, from_fqn, to_fqn, kind, confidence, metadata
FROM   dm_relations
WHERE  workspace_id = $1
  AND (from_fqn LIKE '%' || $2 || '%' OR to_fqn LIKE '%' || $2 || '%')
ORDER  BY from_fqn, to_fqn`
		return r.runRelationQuery(ctx, q, workspaceID, query)
	}
}

// ---------------------------------------------------------------------------
// Descendants — non-port graph traversal (base for DM-09 ImpactService)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (r *PgRelationRepo) runRelationQuery(ctx context.Context, sql string, args ...any) ([]domainmap.Relation, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_relation_repo: query: %w", err)
	}
	defer rows.Close()

	out := make([]domainmap.Relation, 0)
	for rows.Next() {
		rel, err := scanRelation(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_relation_repo: scan row: %w", err)
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func scanRelation(s rowScanner) (domainmap.Relation, error) {
	var (
		ws, from, to, kind string
		confidence         float32
		metaJSON           []byte
	)
	if err := s.Scan(&ws, &from, &to, &kind, &confidence, &metaJSON); err != nil {
		return domainmap.Relation{}, err
	}
	meta, err := unmarshalMetadata(metaJSON)
	if err != nil {
		return domainmap.Relation{}, fmt.Errorf("unmarshal metadata from=%q: %w", from, err)
	}
	return domainmap.Relation{
		WorkspaceID: ws,
		From:        from,
		To:          to,
		Kind:        domainmap.RelationKind(kind),
		Confidence:  confidence,
		Metadata:    meta,
	}, nil
}
