package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ icg.CorrectionStore = (*PgICGCorrectionStore)(nil)

// PgICGCorrectionStore implements icg.CorrectionStore: one transaction per method, every
// change written explicitly (no FK cascade) and every statement scoped by workspace_id.
type PgICGCorrectionStore struct{ pool *pgxpool.Pool }

func NewPgICGCorrectionStore(pool *pgxpool.Pool) *PgICGCorrectionStore {
	return &PgICGCorrectionStore{pool: pool}
}

const icgEdgeColumns = `id, from_id, to_id, relation_type, metadata, workspace_id, created_at`

func (s *PgICGCorrectionStore) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("icg: begin correction tx: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("icg: commit correction tx: %w", err)
	}
	return nil
}

// DeleteEdge removes one edge and returns it as it was.
func (s *PgICGCorrectionStore) DeleteEdge(ctx context.Context, workspaceID, edgeID string) (icg.Edge, error) {
	rows, err := s.pool.Query(ctx,
		`DELETE FROM icg_edges WHERE workspace_id = $1 AND id = $2 RETURNING `+icgEdgeColumns,
		workspaceID, edgeID)
	if err != nil {
		return icg.Edge{}, err
	}
	edges, err := scanEdges(rows)
	rows.Close()
	if err != nil {
		return icg.Edge{}, err
	}
	if len(edges) == 0 {
		return icg.Edge{}, icg.ErrEdgeNotFound
	}
	return edges[0], nil
}

// RemoveEntity deletes the entity; without cascade it refuses while links remain. The check
// and the delete share one transaction under the row lock, so no link slips through.
func (s *PgICGCorrectionStore) RemoveEntity(ctx context.Context, workspaceID, entityID string, cascade bool) (icg.RemovalReport, error) {
	var report icg.RemovalReport
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		ent, err := lockEntity(ctx, tx, workspaceID, entityID)
		if err != nil {
			return err
		}
		report.Entity = ent

		if !cascade {
			if err := refuseWhileLinked(ctx, tx, workspaceID, entityID); err != nil {
				return err
			}
		}

		erows, err := tx.Query(ctx,
			`DELETE FROM icg_edges WHERE workspace_id = $1 AND (from_id = $2 OR to_id = $2) RETURNING `+icgEdgeColumns,
			workspaceID, entityID)
		if err != nil {
			return err
		}
		edges, err := scanEdges(erows)
		erows.Close()
		if err != nil {
			return err
		}
		sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
		report.Edges = edges

		children, err := reparentChildren(ctx, tx, workspaceID, entityID, nil)
		if err != nil {
			return err
		}
		report.Children = children

		tag, err := tx.Exec(ctx, `DELETE FROM icg_entities WHERE workspace_id = $1 AND id = $2`, workspaceID, entityID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return icg.ErrEntityNotFound
		}
		return nil
	})
	if err != nil {
		return icg.RemovalReport{}, err
	}
	return report, nil
}

// ReplaceEntity registers next, moves oldID's edges and children to it and deletes oldID
// in one transaction; next is a plain INSERT, never an upsert, so a taken id is refused.
func (s *PgICGCorrectionStore) ReplaceEntity(ctx context.Context, workspaceID, oldID string, next icg.Entity) (icg.ReplacementReport, error) {
	var report icg.ReplacementReport
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		old, err := lockEntity(ctx, tx, workspaceID, oldID)
		if err != nil {
			return err
		}
		report.Old = old

		if err := insertReplacement(ctx, tx, workspaceID, next); err != nil {
			return err
		}

		brows, err := tx.Query(ctx,
			`SELECT `+icgEdgeColumns+` FROM icg_edges WHERE workspace_id = $1 AND (from_id = $2 OR to_id = $2) FOR UPDATE`,
			workspaceID, oldID)
		if err != nil {
			return err
		}
		before, err := scanEdges(brows)
		brows.Close()
		if err != nil {
			return err
		}
		sort.Slice(before, func(i, j int) bool { return before[i].ID < before[j].ID })
		for _, b := range before {
			after := b
			if after.FromID == oldID {
				after.FromID = next.ID
			}
			if after.ToID == oldID {
				after.ToID = next.ID
			}
			report.Edges = append(report.Edges, icg.EdgeMove{Before: b, After: after})
		}
		if _, err := tx.Exec(ctx, `UPDATE icg_edges SET from_id = $3 WHERE workspace_id = $1 AND from_id = $2`, workspaceID, oldID, next.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE icg_edges SET to_id = $3 WHERE workspace_id = $1 AND to_id = $2`, workspaceID, oldID, next.ID); err != nil {
			return err
		}

		children, err := reparentChildren(ctx, tx, workspaceID, oldID, &next.ID)
		if err != nil {
			return err
		}
		report.Children = children

		tag, err := tx.Exec(ctx, `DELETE FROM icg_entities WHERE workspace_id = $1 AND id = $2`, workspaceID, oldID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return icg.ErrEntityNotFound
		}
		saved, err := (&PgICGStore{pool: s.pool, q: tx}).GetEntity(ctx, workspaceID, next.ID)
		if err != nil {
			return err
		}
		report.New = saved
		return nil
	})
	if err != nil {
		return icg.ReplacementReport{}, err
	}
	return report, nil
}

// lockEntity row-locks the entity so a concurrent link insert waits instead of being
// swallowed by the delete, and returns the entity as it is now.
func lockEntity(ctx context.Context, tx pgx.Tx, workspaceID, id string) (icg.Entity, error) {
	var one int
	if err := tx.QueryRow(ctx,
		`SELECT 1 FROM icg_entities WHERE workspace_id = $1 AND id = $2 FOR UPDATE`,
		workspaceID, id).Scan(&one); err != nil {
		return icg.Entity{}, icgNotFound(err, icg.ErrEntityNotFound)
	}
	return (&PgICGStore{q: tx}).GetEntity(ctx, workspaceID, id)
}

// refuseWhileLinked returns *icg.HasLinksError naming every edge and child
// that still points at the entity, or nil when it stands alone.
func refuseWhileLinked(ctx context.Context, tx pgx.Tx, workspaceID, entityID string) error {
	edgeIDs, err := queryIDs(ctx, tx,
		`SELECT id FROM icg_edges WHERE workspace_id = $1 AND (from_id = $2 OR to_id = $2) ORDER BY id`, workspaceID, entityID)
	if err != nil {
		return err
	}
	childIDs, err := queryIDs(ctx, tx,
		`SELECT id FROM icg_entities WHERE workspace_id = $1 AND parent_id = $2 ORDER BY id`, workspaceID, entityID)
	if err != nil {
		return err
	}
	if len(edgeIDs) == 0 && len(childIDs) == 0 {
		return nil
	}
	return &icg.HasLinksError{EntityID: entityID, EdgeIDs: edgeIDs, ChildIDs: childIDs}
}

func queryIDs(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// reparentChildren points every child of parentID at newParent (nil clears the
// link) and returns the children's ids, sorted.
func reparentChildren(ctx context.Context, tx pgx.Tx, workspaceID, parentID string, newParent *string) ([]string, error) {
	rows, err := tx.Query(ctx,
		`UPDATE icg_entities SET parent_id = $3, updated_at = now() WHERE workspace_id = $1 AND parent_id = $2 RETURNING id`,
		workspaceID, parentID, newParent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Strings(ids)
	return ids, nil
}

func insertReplacement(ctx context.Context, tx pgx.Tx, workspaceID string, e icg.Entity) error {
	var parentID *string
	if e.ParentID != "" {
		parentID = &e.ParentID
	}
	status := string(e.ComplianceStatus)
	if status == "" {
		status = string(icg.StatusUnknown)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO icg_entities (id, type_id, env, name, parent_id, metadata, compliance_status, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, e.ID, e.TypeID, e.Env, e.Name, parentID, []byte(jsonOrNull(e.Metadata)), status, workspaceID)
	if err != nil {
		if icgDuplicate(err) {
			return icg.ErrDuplicateEntity
		}
		return err
	}
	return nil
}
