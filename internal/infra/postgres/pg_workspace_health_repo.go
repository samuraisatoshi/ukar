package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

var _ workspacehealth.DependencyGraphReader = (*PgWorkspaceHealthRepo)(nil)
var _ workspacehealth.DependencyGraphWriter = (*PgWorkspaceHealthRepo)(nil)

// PgWorkspaceHealthRepo implements DependencyGraphReader and DependencyGraphWriter.
type PgWorkspaceHealthRepo struct{ pool *pgxpool.Pool }

// NewPgWorkspaceHealthRepo returns a PgWorkspaceHealthRepo backed by pool.
func NewPgWorkspaceHealthRepo(pool *pgxpool.Pool) *PgWorkspaceHealthRepo {
	return &PgWorkspaceHealthRepo{pool: pool}
}

// UpsertNode inserts or updates a workspace node.
func (r *PgWorkspaceHealthRepo) UpsertNode(ctx context.Context, n workspacehealth.WorkspaceNode) error {
	const q = `
INSERT INTO workspace_nodes (id, name, status, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (id) DO UPDATE SET
    name       = EXCLUDED.name,
    status     = EXCLUDED.status,
    updated_at = NOW()`
	if _, err := r.pool.Exec(ctx, q, n.ID, n.Name, string(n.Status)); err != nil {
		return fmt.Errorf("workspace_health: upsert node %q: %w", n.ID, err)
	}
	return nil
}

// GetNode retrieves a workspace node by ID.
func (r *PgWorkspaceHealthRepo) GetNode(ctx context.Context, workspaceID string) (workspacehealth.WorkspaceNode, error) {
	const q = `SELECT id, name, status FROM workspace_nodes WHERE id = $1`
	var n workspacehealth.WorkspaceNode
	var status string
	err := r.pool.QueryRow(ctx, q, workspaceID).Scan(&n.ID, &n.Name, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspacehealth.WorkspaceNode{}, workspacehealth.ErrWorkspaceNotFound
	}
	if err != nil {
		return workspacehealth.WorkspaceNode{}, fmt.Errorf("workspace_health: get node %q: %w", workspaceID, err)
	}
	n.Status = workspacehealth.HealthStatus(status)
	return n, nil
}

// AddEdge persists a directed dependency edge.
func (r *PgWorkspaceHealthRepo) AddEdge(ctx context.Context, from, to string) error {
	const q = `
INSERT INTO workspace_dep_graph (from_workspace_id, to_workspace_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING`
	if _, err := r.pool.Exec(ctx, q, from, to); err != nil {
		return fmt.Errorf("workspace_health: add edge %q→%q: %w", from, to, err)
	}
	return nil
}

// RemoveEdge deletes a dependency edge. Idempotent.
func (r *PgWorkspaceHealthRepo) RemoveEdge(ctx context.Context, from, to string) error {
	const q = `DELETE FROM workspace_dep_graph WHERE from_workspace_id = $1 AND to_workspace_id = $2`
	if _, err := r.pool.Exec(ctx, q, from, to); err != nil {
		return fmt.Errorf("workspace_health: remove edge %q→%q: %w", from, to, err)
	}
	return nil
}

// LoadGraph returns the full dependency graph for all workspaces.
func (r *PgWorkspaceHealthRepo) LoadGraph(ctx context.Context) (*workspacehealth.DependencyGraph, error) {
	g := workspacehealth.NewDependencyGraph()

	// Load all nodes.
	const nodeQ = `SELECT id, name, status FROM workspace_nodes`
	rows, err := r.pool.Query(ctx, nodeQ)
	if err != nil {
		return nil, fmt.Errorf("workspace_health: load nodes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, status string
		if err := rows.Scan(&id, &name, &status); err != nil {
			return nil, fmt.Errorf("workspace_health: scan node: %w", err)
		}
		g.AddNode(workspacehealth.WorkspaceNode{
			ID:     id,
			Name:   name,
			Status: workspacehealth.HealthStatus(status),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workspace_health: load nodes rows: %w", err)
	}

	// Load all edges.
	const edgeQ = `SELECT from_workspace_id, to_workspace_id FROM workspace_dep_graph`
	erows, err := r.pool.Query(ctx, edgeQ)
	if err != nil {
		return nil, fmt.Errorf("workspace_health: load edges: %w", err)
	}
	defer erows.Close()
	for erows.Next() {
		var from, to string
		if err := erows.Scan(&from, &to); err != nil {
			return nil, fmt.Errorf("workspace_health: scan edge: %w", err)
		}
		// Edges loaded from DB are already cycle-checked; skip error.
		_ = g.AddEdge(from, to) //nolint:errcheck
	}
	if err := erows.Err(); err != nil {
		return nil, fmt.Errorf("workspace_health: load edges rows: %w", err)
	}
	return g, nil
}
