package postgres

import (
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"context"
	"fmt"
)

// ─── Entity ───────────────────────────────────────────────────────────────────
// CD-ICG-WORKSPACE-ID-MANDATORY: entities are keyed by (workspace_id, id),
// never by id alone — two workspaces may register the same env:type:name id
// without colliding. WorkspaceID is mandatory and fail-closed: the app layer
// (RegisterEntity) rejects an empty one before it ever reaches here.

func (s *PgICGStore) UpsertEntity(ctx context.Context, e icg.Entity) error {
	meta := jsonOrNull(e.Metadata)
	parentID := &e.ParentID
	if e.ParentID == "" {
		parentID = nil
	}
	status := string(e.ComplianceStatus)
	if status == "" {
		status = "unknown"
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_entities (id, type_id, env, name, parent_id, metadata, compliance_status, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (workspace_id, id) DO UPDATE SET
			name              = EXCLUDED.name,
			parent_id         = EXCLUDED.parent_id,
			metadata          = EXCLUDED.metadata,
			compliance_status = EXCLUDED.compliance_status,
			updated_at        = now()
	`, e.ID, e.TypeID, e.Env, e.Name, parentID, []byte(meta), status, e.WorkspaceID)
	if err != nil && icgDuplicate(err) {
		return icg.ErrDuplicateEntity
	}
	return err
}

func (s *PgICGStore) GetEntity(ctx context.Context, workspaceID, id string) (icg.Entity, error) {
	var e icg.Entity
	var meta []byte
	var parentID *string
	err := s.q.QueryRow(ctx, `
		SELECT id, type_id, env, name, parent_id, metadata, compliance_status, workspace_id, created_at, updated_at
		FROM icg_entities WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id).Scan(&e.ID, &e.TypeID, &e.Env, &e.Name, &parentID, &meta, &e.ComplianceStatus, &e.WorkspaceID, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return e, icgNotFound(err, icg.ErrEntityNotFound)
	}
	if parentID != nil {
		e.ParentID = *parentID
	}
	e.Metadata = meta
	return e, nil
}

func (s *PgICGStore) GetEntityByName(ctx context.Context, workspaceID, typeID, env, name string) (icg.Entity, error) {
	var e icg.Entity
	var meta []byte
	var parentID *string
	err := s.q.QueryRow(ctx, `
		SELECT id, type_id, env, name, parent_id, metadata, compliance_status, workspace_id, created_at, updated_at
		FROM icg_entities WHERE workspace_id = $1 AND type_id = $2 AND env = $3 AND name = $4
	`, workspaceID, typeID, env, name).Scan(&e.ID, &e.TypeID, &e.Env, &e.Name, &parentID, &meta, &e.ComplianceStatus, &e.WorkspaceID, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return e, icgNotFound(err, icg.ErrEntityNotFound)
	}
	if parentID != nil {
		e.ParentID = *parentID
	}
	e.Metadata = meta
	return e, nil
}

func (s *PgICGStore) ListEntities(ctx context.Context, workspaceID, env, typeID string, status icg.ComplianceStatus) ([]icg.Entity, error) {
	query := `SELECT id, type_id, env, name, parent_id, metadata, compliance_status, workspace_id, created_at, updated_at FROM icg_entities WHERE workspace_id = $1`
	args := []any{workspaceID}
	n := 2
	if env != "" {
		query += fmt.Sprintf(" AND env = $%d", n)
		args = append(args, env)
		n++
	}
	if typeID != "" {
		query += fmt.Sprintf(" AND type_id = $%d", n)
		args = append(args, typeID)
		n++
	}
	if status != "" {
		query += fmt.Sprintf(" AND compliance_status = $%d", n)
		args = append(args, string(status))
	}
	query += " ORDER BY env, type_id, name"

	rows, err := s.q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.Entity
	for rows.Next() {
		var e icg.Entity
		var meta []byte
		var parentID *string
		if err := rows.Scan(&e.ID, &e.TypeID, &e.Env, &e.Name, &parentID, &meta, &e.ComplianceStatus, &e.WorkspaceID, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		if parentID != nil {
			e.ParentID = *parentID
		}
		e.Metadata = meta
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PgICGStore) UpdateEntityCompliance(ctx context.Context, workspaceID, id string, status icg.ComplianceStatus) error {
	tag, err := s.q.Exec(ctx, `
		UPDATE icg_entities SET compliance_status = $1, updated_at = now() WHERE workspace_id = $2 AND id = $3
	`, string(status), workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return icg.ErrEntityNotFound
	}
	return nil
}

func (s *PgICGStore) DeleteEntity(ctx context.Context, workspaceID, id string) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM icg_entities WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return icg.ErrEntityNotFound
	}
	return nil
}
