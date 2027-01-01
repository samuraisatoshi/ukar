package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgUnitOfWork must implement domainmap.UnitOfWork.
var _ domainmap.UnitOfWork = (*PgUnitOfWork)(nil)

// PgUnitOfWork implements domainmap.UnitOfWork using a single pgx transaction.
// All four write operations (entities, relations, snapshot, scope state) are
// committed atomically; a failure at any step rolls back the entire transaction.
//
// All SQL is fully parameterised (OWASP SQL-injection prevention).
type PgUnitOfWork struct {
	pool *pgxpool.Pool
}

// NewPgUnitOfWork returns a PgUnitOfWork backed by pool.
func NewPgUnitOfWork(pool *pgxpool.Pool) *PgUnitOfWork {
	return &PgUnitOfWork{pool: pool}
}

// Persist writes entities, relations, snapshot, and scope state atomically.
// If any write fails the transaction is rolled back and the error is returned.
func (u *PgUnitOfWork) Persist(
	ctx context.Context,
	entities []domainmap.CodeEntity,
	relations []domainmap.Relation,
	snap domainmap.Snapshot,
	scope domainmap.ScopeState,
) error {
	tx, err := u.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_unit_of_work: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck — rollback on failure path only

	// The scope replaces every row it owns, also when the run finds nothing (CD-DOMAINMAP-INVARIANTS T06).
	cover, err := uowScopeCover(ctx, tx, scope)
	if err != nil {
		return err
	}
	runFQNs := entityFQNs(entities)
	if err := uowReleaseRelations(ctx, tx, scope, cover, runFQNs); err != nil {
		return err
	}
	removed, err := uowDeleteStaleEntities(ctx, tx, scope.WorkspaceID, cover, runFQNs)
	if err != nil {
		return err
	}

	for _, e := range entities {
		if err := uowSaveEntity(ctx, tx, e); err != nil {
			return err
		}
	}
	for _, r := range relations {
		if err := uowSaveRelation(ctx, tx, r, scope.ScopeKey); err != nil {
			return err
		}
	}

	if err := uowDeleteDanglingCallees(ctx, tx, scope.WorkspaceID, removed); err != nil {
		return err
	}
	if err := uowPruneOrphanRelations(ctx, tx, scope.WorkspaceID); err != nil {
		return err
	}

	if err := uowSaveSnapshot(ctx, tx, snap); err != nil {
		return err
	}
	if err := uowSaveScope(ctx, tx, scope); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pg_unit_of_work: commit: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Transaction-scoped write helpers (all SQL fully parameterised)
// ---------------------------------------------------------------------------

func uowSaveEntity(ctx context.Context, tx pgx.Tx, e domainmap.CodeEntity) error {
	meta, err := marshalMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("pg_unit_of_work: marshal entity metadata fqn=%q: %w", e.FQN, err)
	}

	var embeddingID *string
	if e.EmbeddingID != "" {
		embeddingID = &e.EmbeddingID
	}

	// EP-118 W3: preserve existing embedding_id and embed_hash when the pure
	// symbol content_hash is unchanged; reset them only when code changed.
	const q = `
INSERT INTO dm_entities
    (workspace_id, fqn, kind, name, package, file, line, embedding_id, metadata, content_hash, embed_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (workspace_id, fqn) DO UPDATE SET
    kind         = EXCLUDED.kind,
    name         = EXCLUDED.name,
    package      = EXCLUDED.package,
    file         = EXCLUDED.file,
    line         = EXCLUDED.line,
    embedding_id = CASE WHEN EXCLUDED.content_hash = dm_entities.content_hash
                       THEN dm_entities.embedding_id ELSE EXCLUDED.embedding_id END,
    embed_hash   = CASE WHEN EXCLUDED.content_hash = dm_entities.content_hash
                       THEN dm_entities.embed_hash ELSE EXCLUDED.embed_hash END,
    metadata     = EXCLUDED.metadata,
    content_hash = EXCLUDED.content_hash`

	if _, err := tx.Exec(ctx, q,
		e.WorkspaceID, e.FQN, string(e.Kind),
		e.Name, e.Package, e.File, e.Line,
		embeddingID, meta, e.ContentHash, e.EmbedHash,
	); err != nil {
		return fmt.Errorf("pg_unit_of_work: save entity fqn=%q: %w", e.FQN, err)
	}
	return nil
}

// uowSaveRelation upserts r and adds scopeKey to the scopes that produced it.
func uowSaveRelation(ctx context.Context, tx pgx.Tx, r domainmap.Relation, scopeKey string) error {
	if r.WorkspaceID == "" {
		return fmt.Errorf("pg_unit_of_work: save relation: WorkspaceID must not be empty")
	}

	meta, err := marshalMetadata(r.Metadata)
	if err != nil {
		return fmt.Errorf("pg_unit_of_work: marshal relation metadata from=%q: %w", r.From, err)
	}

	id := relationID(r.WorkspaceID, r.From, r.To, r.Kind)

	const q = `
INSERT INTO dm_relations (id, workspace_id, from_fqn, to_fqn, kind, confidence, metadata, scope_keys)
VALUES ($1, $2, $3, $4, $5, $6, $7, ARRAY[$8::text])
ON CONFLICT (id) DO UPDATE SET
    confidence = EXCLUDED.confidence,
    metadata   = EXCLUDED.metadata,
    scope_keys = CASE WHEN $8::text = ANY(coalesce(dm_relations.scope_keys, '{}'))
                      THEN dm_relations.scope_keys
                      ELSE coalesce(dm_relations.scope_keys, '{}') || $8::text END`

	if _, err := tx.Exec(ctx, q,
		id, r.WorkspaceID, r.From, r.To,
		string(r.Kind), r.Confidence, meta, scopeKey,
	); err != nil {
		return fmt.Errorf("pg_unit_of_work: save relation from=%q to=%q: %w", r.From, r.To, err)
	}
	return nil
}

func uowSaveSnapshot(ctx context.Context, tx pgx.Tx, s domainmap.Snapshot) error {
	const q = `
INSERT INTO dm_snapshots (id, workspace_id, entity_count, relation_count, count_only, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE SET
    workspace_id   = EXCLUDED.workspace_id,
    entity_count   = EXCLUDED.entity_count,
    relation_count = EXCLUDED.relation_count,
    count_only     = EXCLUDED.count_only,
    created_at     = EXCLUDED.created_at`

	if _, err := tx.Exec(ctx, q,
		s.ID, s.WorkspaceID, s.EntityCount, s.RelationCount, s.CountOnly, s.CreatedAt,
	); err != nil {
		return fmt.Errorf("pg_unit_of_work: save snapshot id=%q: %w", s.ID, err)
	}
	return nil
}

// uowPruneOrphanRelations removes relations whose from_fqn has no entity in any scope of the workspace.
func uowPruneOrphanRelations(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	const q = `
DELETE FROM dm_relations r
WHERE r.workspace_id = $1
  AND NOT EXISTS (
    SELECT 1 FROM dm_entities e
    WHERE e.workspace_id = $1 AND e.fqn = r.from_fqn
  )`
	if _, err := tx.Exec(ctx, q, workspaceID); err != nil {
		return fmt.Errorf("pg_unit_of_work: prune orphan relations ws=%q: %w", workspaceID, err)
	}
	return nil
}

func uowSaveScope(ctx context.Context, tx pgx.Tx, s domainmap.ScopeState) error {
	fileListParam, err := encodeFileList(s.FileList) // defined in pg_extract_state_repo.go (same package)
	if err != nil {
		return fmt.Errorf("pg_unit_of_work: encode file_list ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}

	const q = `
INSERT INTO dm_scope_state (workspace_id, scope_key, last_mode, file_list, updated_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (workspace_id, scope_key) DO UPDATE
    SET last_mode  = EXCLUDED.last_mode,
        file_list  = EXCLUDED.file_list,
        updated_at = now()`

	if _, err := tx.Exec(ctx, q,
		s.WorkspaceID, s.ScopeKey, string(s.LastMode), fileListParam,
	); err != nil {
		return fmt.Errorf("pg_unit_of_work: save scope ws=%q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}
	return nil
}
