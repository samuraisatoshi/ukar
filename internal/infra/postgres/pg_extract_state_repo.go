package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgExtractStateRepo must implement domainmap.ScopeStateRepo.
var _ domainmap.ScopeStateRepo = (*PgExtractStateRepo)(nil)

// PgExtractStateRepo is a Postgres-backed implementation of domainmap.ScopeStateRepo.
// There is at most one row per (workspace_id, scope_key) — that composite pair
// is the primary key in dm_scope_state (EP-DOMAINMAP-MULTI-ROOT, migration 0117).
//
// Intentionally without a production consumer as of CD-DOMAINMAP-SCOPE-
// OVERLAP-RESIDUALS: query_service.Implementors used to call GetAll here to
// gate on ScopeState.Language/Mode, but that gate was replaced by a per-edge
// Relation.Metadata check (round-2 review Critical — the scope-level gate
// rejected Language="", the common no-DomainRoot-registered case). The
// WRITE side is still live (service.go builds ScopeState, pg_unit_of_work.go
// uowSaveScope persists it every analyze) — this repo's List/GetAll is just
// unread for now. Do NOT delete this type/file on your own: that would
// leave a write-only table with zero test coverage of the read path. Either
// restore a real consumer, or remove the port+adapter+test+uowSaveScope
// together as one deliberate decision (a follow-up card, not a drive-by).
//
// Nil vs empty FileList distinction:
//   - FileList == nil                    → file_list column stores SQL NULL.
//   - FileList non-nil (empty or filled) → file_list column stores a JSON array.
//
// On Get, SQL NULL maps back to FileList == nil; a JSON array decodes to the slice.
// The updated_at column is an operational persistence timestamp set by the DB via now().
type PgExtractStateRepo struct {
	pool *pgxpool.Pool
}

// NewPgExtractStateRepo returns a PgExtractStateRepo backed by the supplied pool.
// The caller owns the pool lifetime; Close is not called by this repo.
func NewPgExtractStateRepo(pool *pgxpool.Pool) *PgExtractStateRepo {
	return &PgExtractStateRepo{pool: pool}
}

// GetAll retrieves every ScopeState persisted for workspaceID — one per
// scope_key (see domainmap.ScopeStateRepo). Returns an empty, non-nil slice
// when nothing has been persisted yet (never domainmap.ErrNotFound).
func (r *PgExtractStateRepo) GetAll(ctx context.Context, workspaceID string) ([]domainmap.ScopeState, error) {
	const sqlGetAll = `
SELECT scope_key, last_mode, file_list
FROM   dm_scope_state
WHERE  workspace_id = $1`

	rows, err := r.pool.Query(ctx, sqlGetAll, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_extract_state: get all %q: %w", workspaceID, err)
	}
	defer rows.Close()

	states := make([]domainmap.ScopeState, 0)
	for rows.Next() {
		var (
			scopeKey    string
			lastMode    string
			fileListRaw []byte
		)
		if err := rows.Scan(&scopeKey, &lastMode, &fileListRaw); err != nil {
			return nil, fmt.Errorf("pg_extract_state: scan %q: %w", workspaceID, err)
		}

		state := domainmap.ScopeState{
			WorkspaceID: workspaceID,
			ScopeKey:    scopeKey,
			LastMode:    domainmap.ExtractMode(lastMode),
			// FileList starts as nil — only populated below when file_list is not NULL.
		}
		if fileListRaw != nil {
			var files []string
			if err := json.Unmarshal(fileListRaw, &files); err != nil {
				return nil, fmt.Errorf("pg_extract_state: unmarshal file_list %q scope=%q: %w", workspaceID, scopeKey, err)
			}
			state.FileList = files
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_extract_state: rows %q: %w", workspaceID, err)
	}

	return states, nil
}

// Save inserts or replaces the ScopeState for (s.WorkspaceID, s.ScopeKey) —
// upsert by the composite (workspace_id, scope_key) key, NOT workspace_id
// alone (EP-DOMAINMAP-MULTI-ROOT: a workspace has one row per scope).
//
//   - FileList == nil   → file_list column is set to SQL NULL.
//   - FileList non-nil  → file_list column is set to the JSON-encoded array.
//
// updated_at is set by the database via now() — it is an operational column,
// not a domain invariant.
func (r *PgExtractStateRepo) Save(ctx context.Context, s domainmap.ScopeState) error {
	fileListParam, err := encodeFileList(s.FileList)
	if err != nil {
		return fmt.Errorf("pg_extract_state: encode file_list %q: %w", s.WorkspaceID, err)
	}

	const sqlUpsert = `
INSERT INTO dm_scope_state (workspace_id, scope_key, last_mode, file_list, updated_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (workspace_id, scope_key) DO UPDATE
    SET last_mode  = EXCLUDED.last_mode,
        file_list  = EXCLUDED.file_list,
        updated_at = now()`

	if _, err := r.pool.Exec(ctx, sqlUpsert,
		s.WorkspaceID,
		s.ScopeKey,
		string(s.LastMode),
		fileListParam,
	); err != nil {
		return fmt.Errorf("pg_extract_state: save %q scope=%q: %w", s.WorkspaceID, s.ScopeKey, err)
	}

	return nil
}

// encodeFileList marshals files for JSONB storage, preserving the nil/non-nil distinction.
// Returns (nil, nil) — SQL NULL — when files is nil.
// Returns ([]byte, nil) containing a JSON array otherwise (including empty slice → "[]").
func encodeFileList(files []string) (any, error) {
	if files == nil {
		return nil, nil
	}
	b, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	return b, nil
}
