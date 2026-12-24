package postgres

// pg_code_graph_reader.go — read the security roles, call edges and entity files of a workspace (CD-SECSURF-ATTACK-PATHS). Read only.

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// PgCodeGraphReader reads dm_entity_roles (migration 0159), dm_relations and dm_entities.
type PgCodeGraphReader struct{ pool *pgxpool.Pool }

// NewPgCodeGraphReader returns a reader over the pool.
func NewPgCodeGraphReader(pool *pgxpool.Pool) *PgCodeGraphReader {
	return &PgCodeGraphReader{pool: pool}
}

// Roles gives every role row of the workspace, sorted by FQN and role.
func (r *PgCodeGraphReader) Roles(ctx context.Context, workspaceID string) ([]domainmap.EntityRole, error) {
	rows, err := r.pool.Query(ctx, `SELECT fqn, role, rule_id, line FROM dm_entity_roles WHERE workspace_id = $1 ORDER BY fqn, role`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: roles of %s: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []domainmap.EntityRole
	for rows.Next() {
		var er domainmap.EntityRole
		var role string
		if err := rows.Scan(&er.FQN, &role, &er.RuleID, &er.Line); err != nil {
			return nil, fmt.Errorf("pg_code_graph_reader: scan role: %w", err)
		}
		er.Role = domainmap.SecRole(role)
		out = append(out, er)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: roles of %s: %w", workspaceID, err)
	}
	return out, nil
}

// Calls gives every call edge of the workspace (caller to callee), sorted.
func (r *PgCodeGraphReader) Calls(ctx context.Context, workspaceID string) ([]domainmap.Relation, error) {
	rows, err := r.pool.Query(ctx, `SELECT from_fqn, to_fqn FROM dm_relations WHERE workspace_id = $1 AND kind = $2 ORDER BY from_fqn, to_fqn`,
		workspaceID, string(domainmap.RelationKindCalls))
	if err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: calls of %s: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []domainmap.Relation
	for rows.Next() {
		rel := domainmap.Relation{Kind: domainmap.RelationKindCalls, WorkspaceID: workspaceID}
		if err := rows.Scan(&rel.From, &rel.To); err != nil {
			return nil, fmt.Errorf("pg_code_graph_reader: scan call: %w", err)
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: calls of %s: %w", workspaceID, err)
	}
	return out, nil
}

// EntityFiles gives the file of each named entity. An entity that is not stored is not in the map.
func (r *PgCodeGraphReader) EntityFiles(ctx context.Context, workspaceID string, fqns []string) (map[string]string, error) {
	out := make(map[string]string, len(fqns))
	if len(fqns) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT fqn, file FROM dm_entities WHERE workspace_id = $1 AND fqn = ANY($2::text[])`, workspaceID, fqns)
	if err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: files of %s: %w", workspaceID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var fqn, file string
		if err := rows.Scan(&fqn, &file); err != nil {
			return nil, fmt.Errorf("pg_code_graph_reader: scan file: %w", err)
		}
		out[fqn] = file
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_code_graph_reader: files of %s: %w", workspaceID, err)
	}
	return out, nil
}
