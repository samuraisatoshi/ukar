package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	_ domain.NodeRepo = (*PgOntologyRepo)(nil)
	_ domain.EdgeRepo = (*PgOntologyRepo)(nil)
)

const (
	defaultLineageDepth = 4
	maxLineageDepth     = 8
)

// PgOntologyRepo implements domain ontology NodeRepo and EdgeRepo backed by Postgres.
type PgOntologyRepo struct {
	pool *pgxpool.Pool
}

// NewPgOntologyRepo creates a PgOntologyRepo using pool.
func NewPgOntologyRepo(pool *pgxpool.Pool) *PgOntologyRepo {
	return &PgOntologyRepo{pool: pool}
}

func (r *PgOntologyRepo) UpsertNode(ctx context.Context, n domain.OntologyNode) error {
	meta, err := marshalStringMap(n.Metadata)
	if err != nil {
		return fmt.Errorf("ontology: marshal node metadata: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO onto_nodes (
			workspace_id, id, kind, title, description, status,
			criticality, owner, content_hash, metadata, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (workspace_id, id) DO UPDATE SET
			kind         = EXCLUDED.kind,
			title        = EXCLUDED.title,
			description  = EXCLUDED.description,
			status       = EXCLUDED.status,
			criticality  = EXCLUDED.criticality,
			owner        = EXCLUDED.owner,
			content_hash = EXCLUDED.content_hash,
			metadata     = EXCLUDED.metadata,
			updated_at   = EXCLUDED.updated_at
	`, n.WorkspaceID, n.ID, string(n.Kind), n.Title, n.Description, string(n.Status),
		string(n.Criticality), n.Owner, n.ContentHash, meta, n.CreatedAt, n.UpdatedAt)
	if err != nil {
		return fmt.Errorf("ontology: upsert node %q: %w", n.ID, err)
	}
	return nil
}

func (r *PgOntologyRepo) GetNode(ctx context.Context, workspaceID, id string) (domain.OntologyNode, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT workspace_id, id, kind, title, description, status,
		       criticality, owner, content_hash, metadata, created_at, updated_at
		FROM onto_nodes
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	n, err := scanOntologyNode(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.OntologyNode{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.OntologyNode{}, fmt.Errorf("ontology: get node %q: %w", id, err)
	}
	return n, nil
}

func (r *PgOntologyRepo) ListNodes(ctx context.Context, workspaceID string, f domain.NodeFilter) ([]domain.OntologyNode, error) {
	var b strings.Builder
	b.WriteString(`SELECT workspace_id, id, kind, title, description, status, criticality, owner, content_hash, metadata, created_at, updated_at FROM onto_nodes WHERE workspace_id = $1`)
	args := []any{workspaceID}
	argN := 2
	if f.Kind != "" {
		b.WriteString(fmt.Sprintf(" AND kind = $%d", argN))
		args = append(args, string(f.Kind))
		argN++
	}
	if f.Status != "" {
		b.WriteString(fmt.Sprintf(" AND status = $%d", argN))
		args = append(args, string(f.Status))
		argN++
	}
	if f.Criticality != "" {
		b.WriteString(fmt.Sprintf(" AND criticality = $%d", argN))
		args = append(args, string(f.Criticality))
		argN++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		b.WriteString(fmt.Sprintf(" AND (id ILIKE $%d OR title ILIKE $%d OR description ILIKE $%d)", argN, argN, argN))
		args = append(args, "%"+q+"%")
		argN++
	}
	b.WriteString(" ORDER BY updated_at DESC, id ASC")
	if f.Limit > 0 {
		b.WriteString(fmt.Sprintf(" LIMIT $%d", argN))
		args = append(args, f.Limit)
	}

	rows, err := r.pool.Query(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("ontology: list nodes: %w", err)
	}
	defer rows.Close()

	out := make([]domain.OntologyNode, 0)
	for rows.Next() {
		n, err := scanOntologyNode(rows)
		if err != nil {
			return nil, fmt.Errorf("ontology: scan node: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *PgOntologyRepo) DeleteNode(ctx context.Context, workspaceID, id string) error {
	_, _ = r.pool.Exec(ctx, `
		DELETE FROM onto_edges
		WHERE workspace_id = $1 AND ((from_kind = 'ontology' AND from_id = $2) OR (to_kind = 'ontology' AND to_id = $2))
	`, workspaceID, id)
	tag, err := r.pool.Exec(ctx, `DELETE FROM onto_nodes WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("ontology: delete node %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PgOntologyRepo) UpsertEdge(ctx context.Context, e domain.OntologyEdge) error {
	meta, err := marshalStringMap(e.Metadata)
	if err != nil {
		return fmt.Errorf("ontology: marshal edge metadata: %w", err)
	}
	// Update in place when the caller reuses an existing (workspace_id, id) with a new target/source.
	tag, err := r.pool.Exec(ctx, `
		UPDATE onto_edges
		SET from_kind    = $3,
		    from_id      = $4,
		    to_kind      = $5,
		    to_id        = $6,
		    kind         = $7,
		    status       = $8,
		    provenance   = $9,
		    confidence   = $10,
		    evidence_ref = $11,
		    target_hash  = $12,
		    metadata     = $13,
		    updated_at   = $14
		WHERE workspace_id = $1 AND id = $2
	`, e.WorkspaceID, e.ID, string(e.FromKind), e.FromID, string(e.ToKind), e.ToID, string(e.Kind),
		string(e.Status), string(e.Provenance), e.Confidence, e.EvidenceRef, e.TargetHash, meta, e.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %v", domain.ErrEdgeConflict, err)
		}
		return fmt.Errorf("ontology: update edge %q: %w", e.ID, err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO onto_edges (
			workspace_id, id, from_kind, from_id, to_kind, to_id, kind,
			status, provenance, confidence, evidence_ref, target_hash, metadata, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (workspace_id, from_kind, from_id, to_kind, to_id, kind) DO UPDATE SET
			status       = EXCLUDED.status,
			provenance   = EXCLUDED.provenance,
			confidence   = EXCLUDED.confidence,
			evidence_ref = EXCLUDED.evidence_ref,
			target_hash  = EXCLUDED.target_hash,
			metadata     = EXCLUDED.metadata,
			updated_at   = EXCLUDED.updated_at
	`, e.WorkspaceID, e.ID, string(e.FromKind), e.FromID, string(e.ToKind), e.ToID, string(e.Kind),
		string(e.Status), string(e.Provenance), e.Confidence, e.EvidenceRef, e.TargetHash, meta, e.CreatedAt, e.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %v", domain.ErrEdgeConflict, err)
		}
		return fmt.Errorf("ontology: upsert edge %q: %w", e.ID, err)
	}
	return nil
}

func (r *PgOntologyRepo) GetEdge(ctx context.Context, workspaceID, id string) (domain.OntologyEdge, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT workspace_id, id, from_kind, from_id, to_kind, to_id, kind,
		       status, provenance, confidence, evidence_ref, target_hash, metadata, created_at, updated_at
		FROM onto_edges
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	e, err := scanOntologyEdge(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.OntologyEdge{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.OntologyEdge{}, fmt.Errorf("ontology: get edge %q: %w", id, err)
	}
	return e, nil
}

func (r *PgOntologyRepo) ListEdges(ctx context.Context, workspaceID string, f domain.EdgeFilter) ([]domain.OntologyEdge, error) {
	var b strings.Builder
	b.WriteString(`SELECT workspace_id, id, from_kind, from_id, to_kind, to_id, kind, status, provenance, confidence, evidence_ref, target_hash, metadata, created_at, updated_at FROM onto_edges WHERE workspace_id = $1`)
	args := []any{workspaceID}
	argN := 2
	if f.FromKind != "" {
		b.WriteString(fmt.Sprintf(" AND from_kind = $%d", argN))
		args = append(args, string(f.FromKind))
		argN++
	}
	if f.FromID != "" {
		b.WriteString(fmt.Sprintf(" AND from_id = $%d", argN))
		args = append(args, f.FromID)
		argN++
	}
	if f.ToKind != "" {
		b.WriteString(fmt.Sprintf(" AND to_kind = $%d", argN))
		args = append(args, string(f.ToKind))
		argN++
	}
	if f.ToID != "" {
		b.WriteString(fmt.Sprintf(" AND to_id = $%d", argN))
		args = append(args, f.ToID)
		argN++
	}
	if f.Kind != "" {
		b.WriteString(fmt.Sprintf(" AND kind = $%d", argN))
		args = append(args, string(f.Kind))
		argN++
	}
	if f.Status != "" {
		b.WriteString(fmt.Sprintf(" AND status = $%d", argN))
		args = append(args, string(f.Status))
		argN++
	}
	b.WriteString(" ORDER BY updated_at DESC, id ASC")
	if f.Limit > 0 {
		b.WriteString(fmt.Sprintf(" LIMIT $%d", argN))
		args = append(args, f.Limit)
	}

	rows, err := r.pool.Query(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("ontology: list edges: %w", err)
	}
	defer rows.Close()

	out := make([]domain.OntologyEdge, 0)
	for rows.Next() {
		e, err := scanOntologyEdge(rows)
		if err != nil {
			return nil, fmt.Errorf("ontology: scan edge: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *PgOntologyRepo) UpdateEdgeStatus(ctx context.Context, workspaceID, id string, status domain.LifecycleStatus, targetHash string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE onto_edges
		SET status = $3,
		    target_hash = CASE WHEN $4 <> '' THEN $4 ELSE target_hash END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id, string(status), targetHash)
	if err != nil {
		return fmt.Errorf("ontology: update edge status %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PgOntologyRepo) DeleteEdge(ctx context.Context, workspaceID, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM onto_edges WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("ontology: delete edge %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanOntologyNode(s rowScanner) (domain.OntologyNode, error) {
	var n domain.OntologyNode
	var kind, status, crit string
	var metaRaw []byte
	if err := s.Scan(
		&n.WorkspaceID, &n.ID, &kind, &n.Title, &n.Description, &status,
		&crit, &n.Owner, &n.ContentHash, &metaRaw, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return domain.OntologyNode{}, err
	}
	n.Kind = domain.NodeKind(kind)
	n.Status = domain.LifecycleStatus(status)
	n.Criticality = domain.Criticality(crit)
	n.Metadata = unmarshalStringMap(metaRaw)
	return n, nil
}

func scanOntologyEdge(s rowScanner) (domain.OntologyEdge, error) {
	var e domain.OntologyEdge
	var fromKind, toKind, relKind, status, prov string
	var metaRaw []byte
	if err := s.Scan(
		&e.WorkspaceID, &e.ID, &fromKind, &e.FromID, &toKind, &e.ToID,
		&relKind, &status, &prov, &e.Confidence, &e.EvidenceRef, &e.TargetHash,
		&metaRaw, &e.CreatedAt, &e.UpdatedAt,
	); err != nil {
		return domain.OntologyEdge{}, err
	}
	e.FromKind = domain.EndpointKind(fromKind)
	e.ToKind = domain.EndpointKind(toKind)
	e.Kind = domain.RelationKind(relKind)
	e.Status = domain.LifecycleStatus(status)
	e.Provenance = domain.Provenance(prov)
	e.Metadata = unmarshalStringMap(metaRaw)
	return e, nil
}

func collectOntologyNodeIDs(dst map[string]struct{}, e domain.OntologyEdge) {
	if e.FromKind == domain.EndpointOntology {
		dst[e.FromID] = struct{}{}
	}
	if e.ToKind == domain.EndpointOntology {
		dst[e.ToID] = struct{}{}
	}
}

func marshalStringMap(m map[string]string) ([]byte, error) {
	if len(m) == 0 {
		return []byte(`{}`), nil
	}
	return json.Marshal(m)
}

func unmarshalStringMap(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]string
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}
