package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Compile-time assertions — PgEntityRepo must satisfy all three entity ports.
var (
	_ domainmap.EntityReader  = (*PgEntityRepo)(nil)
	_ domainmap.EntityWriter  = (*PgEntityRepo)(nil)
	_ domainmap.EntityQuerier = (*PgEntityRepo)(nil)
)

// PgEntityRepo is the pgx/v5 adapter for EntityReader, EntityWriter, and
// EntityQuerier ports of the domainmap bounded context.
//
// All SQL is fully parameterised (no user-data string concatenation) in
// compliance with OWASP SQL-injection prevention guidelines.
type PgEntityRepo struct {
	pool *pgxpool.Pool
}

// NewPgEntityRepo returns a PgEntityRepo backed by pool. The caller owns the
// pool lifetime; Close is never called by the repo.
func NewPgEntityRepo(pool *pgxpool.Pool) *PgEntityRepo {
	return &PgEntityRepo{pool: pool}
}

// ---------------------------------------------------------------------------
// EntityWriter
// ---------------------------------------------------------------------------

// Save upserts a CodeEntity into dm_entities using ON CONFLICT (workspace_id,
// fqn). All mutable columns are overwritten on conflict. An empty EmbeddingID
// is stored as NULL so the FK constraint is respected.
func (r *PgEntityRepo) Save(ctx context.Context, e domainmap.CodeEntity) error {
	meta, err := marshalMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("pg_entity_repo: marshal metadata fqn=%q: %w", e.FQN, err)
	}

	var embeddingID *string
	if e.EmbeddingID != "" {
		embeddingID = &e.EmbeddingID
	}

	// EP-118 W3: preserve existing embedding_id and embed_hash when the pure
	// symbol content_hash is unchanged; reset them only when code changed.
	const q = `
INSERT INTO dm_entities
    (workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, content_hash, embed_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (workspace_id, fqn) DO UPDATE SET
    kind         = EXCLUDED.kind,
    name         = EXCLUDED.name,
    package      = EXCLUDED.package,
    file         = EXCLUDED.file,
    line         = EXCLUDED.line,
    end_line     = EXCLUDED.end_line,
    embedding_id = CASE WHEN EXCLUDED.content_hash = dm_entities.content_hash
                       THEN dm_entities.embedding_id ELSE EXCLUDED.embedding_id END,
    embed_hash   = CASE WHEN EXCLUDED.content_hash = dm_entities.content_hash
                       THEN dm_entities.embed_hash ELSE EXCLUDED.embed_hash END,
    metadata     = EXCLUDED.metadata,
    content_hash = EXCLUDED.content_hash`

	if _, err := r.pool.Exec(ctx, q,
		e.WorkspaceID, e.FQN, string(e.Kind),
		e.Name, e.Package, e.File, e.Line, e.EndLine,
		embeddingID, meta, e.ContentHash, e.EmbedHash,
	); err != nil {
		return fmt.Errorf("pg_entity_repo: save fqn=%q: %w", e.FQN, err)
	}
	return nil
}

// Delete removes the entity identified by (fqn, workspaceID). Deleting a
// non-existent entity is a no-op (not an error).
func (r *PgEntityRepo) Delete(ctx context.Context, fqn, workspaceID string) error {
	const q = `DELETE FROM dm_entities WHERE workspace_id = $1 AND fqn = $2`
	if _, err := r.pool.Exec(ctx, q, workspaceID, fqn); err != nil {
		return fmt.Errorf("pg_entity_repo: delete fqn=%q ws=%q: %w", fqn, workspaceID, err)
	}
	return nil
}

// DeleteAll removes every entity belonging to workspaceID. Ghost vectors left behind are
// removed by PgVectorPurger (12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md).
func (r *PgEntityRepo) DeleteAll(ctx context.Context, workspaceID string) error {
	const q = `DELETE FROM dm_entities WHERE workspace_id = $1`
	if _, err := r.pool.Exec(ctx, q, workspaceID); err != nil {
		return fmt.Errorf("pg_entity_repo: delete_all ws=%q: %w", workspaceID, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// EntityReader
// ---------------------------------------------------------------------------

// Get retrieves the CodeEntity identified by (fqn, workspaceID).
// Returns domainmap.ErrNotFound when no matching row exists.
func (r *PgEntityRepo) Get(ctx context.Context, fqn, workspaceID string) (domainmap.CodeEntity, error) {
	const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  workspace_id = $1 AND fqn = $2`

	e, err := scanEntity(r.pool.QueryRow(ctx, q, workspaceID, fqn))
	if errors.Is(err, pgx.ErrNoRows) {
		return domainmap.CodeEntity{}, domainmap.ErrNotFound
	}
	if err != nil {
		return domainmap.CodeEntity{}, fmt.Errorf("pg_entity_repo: get fqn=%q: %w", fqn, err)
	}
	return e, nil
}

// List returns all CodeEntity records for workspaceID, ordered by fqn.
// Returns a non-nil empty slice when no entities exist.
func (r *PgEntityRepo) List(ctx context.Context, workspaceID string) ([]domainmap.CodeEntity, error) {
	const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  workspace_id = $1
ORDER  BY fqn`
	return r.runEntityQuery(ctx, q, workspaceID)
}

// ListByFile returns all CodeEntity records declared in file within
// workspaceID, ordered by line — backed by the (workspace_id, file) index
// (CD-DOMAINMAP-ENDLINE) so this never falls back to a sequential scan.
func (r *PgEntityRepo) ListByFile(ctx context.Context, workspaceID, file string) ([]domainmap.CodeEntity, error) {
	const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  workspace_id = $1 AND file = $2
ORDER  BY line`
	return r.runEntityQuery(ctx, q, workspaceID, file)
}

// ListPendingEmbedding returns up to limit entities across ALL workspaces that
// have no embedding yet (embedding_id = ”), ordered by workspace then fqn so a
// draining worker processes workspaces round-robin-fair (EP-118 W2). Read-only.
func (r *PgEntityRepo) ListPendingEmbedding(ctx context.Context, limit int) ([]domainmap.CodeEntity, error) {
	if limit <= 0 {
		limit = 256
	}
	const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  embedding_id IS NULL OR embedding_id = ''
ORDER  BY workspace_id, fqn
LIMIT  $1`
	return r.runEntityQuery(ctx, q, limit)
}

// SetEmbeddingID sets embedding_id for one entity (EP-118 W2), marking it embedded.
func (r *PgEntityRepo) SetEmbeddingID(ctx context.Context, workspaceID, fqn, embeddingID string) error {
	const q = `UPDATE dm_entities SET embedding_id = $3 WHERE workspace_id = $1 AND fqn = $2`
	if _, err := r.pool.Exec(ctx, q, workspaceID, fqn, embeddingID); err != nil {
		return fmt.Errorf("pg_entity_repo: set embedding_id fqn=%q ws=%q: %w", fqn, workspaceID, err)
	}
	return nil
}

// SetEmbeddingWithHash sets embedding_id and embed_hash without mutating content_hash.
func (r *PgEntityRepo) SetEmbeddingWithHash(ctx context.Context, workspaceID, fqn, embeddingID, embedHash string) error {
	const q = `UPDATE dm_entities SET embedding_id = $3, embed_hash = $4 WHERE workspace_id = $1 AND fqn = $2`
	if _, err := r.pool.Exec(ctx, q, workspaceID, fqn, embeddingID, embedHash); err != nil {
		return fmt.Errorf("pg_entity_repo: set embedding_id+hash fqn=%q ws=%q: %w", fqn, workspaceID, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// EntityQuerier — v1 pragmatic filter
// ---------------------------------------------------------------------------

// Query implements EntityQuerier with the v1 filter contract below.
//
// # Query v1 contract
//
// Supported syntax (case-sensitive):
//   - ""             — returns all entities for the workspace (equivalent to List)
//   - "kind:<value>" — filters by entity kind; value is the EntityKind string
//     e.g. "kind:interface", "kind:struct", "kind:func"
//   - "<substring>"  — returns entities whose FQN contains substring (LIKE %…%)
//
// Limitations: boolean operators, multiple predicates, and a full DSL are NOT
// supported in v1. This contract will be evolved in DM-08 (Query service).
func (r *PgEntityRepo) Query(ctx context.Context, workspaceID, query string) ([]domainmap.CodeEntity, error) {
	const kindPfx = "kind:"
	switch {
	case query == "":
		return r.List(ctx, workspaceID)
	case strings.HasPrefix(query, kindPfx):
		kind := strings.TrimPrefix(query, kindPfx)
		const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  workspace_id = $1 AND kind = $2
ORDER  BY fqn`
		return r.runEntityQuery(ctx, q, workspaceID, kind)
	default:
		const q = `
SELECT workspace_id, fqn, kind, name, package, file, line, end_line, embedding_id, metadata, COALESCE(content_hash, ''), COALESCE(embed_hash, '')
FROM   dm_entities
WHERE  workspace_id = $1 AND fqn LIKE '%' || $2 || '%'
ORDER  BY fqn`
		return r.runEntityQuery(ctx, q, workspaceID, query)
	}
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// runEntityQuery executes a SELECT and returns the scanned CodeEntity slice.
func (r *PgEntityRepo) runEntityQuery(ctx context.Context, sql string, args ...any) ([]domainmap.CodeEntity, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_entity_repo: query: %w", err)
	}
	defer rows.Close()

	out := make([]domainmap.CodeEntity, 0)
	for rows.Next() {
		e, err := scanEntity(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_entity_repo: scan row: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// rowScanner is satisfied by both pgx.Row (QueryRow) and pgx.Rows (Query),
// allowing scanEntity to be shared between single-row and multi-row paths.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanEntity reads one CodeEntity from a pgx row scanner.
func scanEntity(s rowScanner) (domainmap.CodeEntity, error) {
	var (
		ws, fqn, kind, name, pkg, file string
		line, endLine                  int
		embeddingID                    *string
		metaJSON                       []byte
		contentHash, embedHash         string
	)
	if err := s.Scan(&ws, &fqn, &kind, &name, &pkg, &file, &line, &endLine, &embeddingID, &metaJSON, &contentHash, &embedHash); err != nil {
		return domainmap.CodeEntity{}, err
	}
	meta, err := unmarshalMetadata(metaJSON)
	if err != nil {
		return domainmap.CodeEntity{}, fmt.Errorf("unmarshal metadata fqn=%q: %w", fqn, err)
	}
	e := domainmap.CodeEntity{
		WorkspaceID: ws,
		FQN:         fqn,
		Kind:        domainmap.EntityKind(kind),
		Name:        name,
		Package:     pkg,
		File:        file,
		Line:        line,
		EndLine:     endLine,
		ContentHash: contentHash,
		EmbedHash:   embedHash,
		Metadata:    meta,
	}
	if embeddingID != nil {
		e.EmbeddingID = *embeddingID
	}
	return e, nil
}

// unmarshalMetadata converts JSONB bytes (from pgx scan) to map[string]string.
// Nil input, empty input, and the JSON literal "null" all produce an empty map.
func unmarshalMetadata(b []byte) (map[string]string, error) {
	if len(b) == 0 || string(b) == "null" {
		return make(map[string]string), nil
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("unmarshal metadata: %w", err)
	}
	if m == nil {
		return make(map[string]string), nil
	}
	return m, nil
}
