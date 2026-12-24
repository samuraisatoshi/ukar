package postgres

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

func (r *PgOntologyRepo) Lineage(
	ctx context.Context,
	workspaceID string,
	rootKind domain.EndpointKind,
	rootID string,
	dir domain.LineageDirection,
	maxDepth int,
) (domain.LineageResult, error) {
	if maxDepth <= 0 {
		maxDepth = defaultLineageDepth
	}
	if maxDepth > maxLineageDepth {
		maxDepth = maxLineageDepth
	}
	if dir == "" {
		dir = domain.DirectionBoth
	}

	res := domain.LineageResult{
		RootKind: rootKind,
		RootID:   rootID,
		Hops:     make([]domain.LineageHop, 0),
		Nodes:    make(map[string]domain.OntologyNode),
	}

	seenEdge := make(map[string]struct{})
	nodeIDs := make(map[string]struct{})
	if rootKind == domain.EndpointOntology {
		nodeIDs[rootID] = struct{}{}
	}

	if dir == domain.DirectionDownstream || dir == domain.DirectionBoth {
		hops, err := r.walkLineage(ctx, workspaceID, rootKind, rootID, "downstream", maxDepth)
		if err != nil {
			return domain.LineageResult{}, err
		}
		for _, h := range hops {
			if _, ok := seenEdge[h.Edge.ID]; ok {
				continue
			}
			seenEdge[h.Edge.ID] = struct{}{}
			res.Hops = append(res.Hops, h)
			collectOntologyNodeIDs(nodeIDs, h.Edge)
		}
	}

	if dir == domain.DirectionUpstream || dir == domain.DirectionBoth {
		hops, err := r.walkLineage(ctx, workspaceID, rootKind, rootID, "upstream", maxDepth)
		if err != nil {
			return domain.LineageResult{}, err
		}
		for _, h := range hops {
			if _, ok := seenEdge[h.Edge.ID]; ok {
				continue
			}
			seenEdge[h.Edge.ID] = struct{}{}
			res.Hops = append(res.Hops, h)
			collectOntologyNodeIDs(nodeIDs, h.Edge)
		}
	}

	if len(nodeIDs) > 0 {
		ids := make([]string, 0, len(nodeIDs))
		for id := range nodeIDs {
			ids = append(ids, id)
		}
		rows, err := r.pool.Query(ctx, `
			SELECT workspace_id, id, kind, title, description, status,
			       criticality, owner, content_hash, metadata, created_at, updated_at
			FROM onto_nodes
			WHERE workspace_id = $1 AND id = ANY($2)
		`, workspaceID, ids)
		if err != nil {
			return domain.LineageResult{}, fmt.Errorf("ontology: hydrate lineage nodes: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			n, err := scanOntologyNode(rows)
			if err != nil {
				return domain.LineageResult{}, err
			}
			res.Nodes[n.ID] = n
		}
		if err := rows.Err(); err != nil {
			return domain.LineageResult{}, err
		}
	}

	return res, nil
}

func (r *PgOntologyRepo) walkLineage(
	ctx context.Context,
	workspaceID string,
	rootKind domain.EndpointKind,
	rootID string,
	direction string,
	maxDepth int,
) ([]domain.LineageHop, error) {
	var query string
	if direction == "downstream" {
		query = `
		WITH RECURSIVE walk (depth, edge_id, visited, cur_kind, cur_id) AS (
			SELECT 1, e.id,
			       ARRAY[e.from_kind || ':' || e.from_id, e.to_kind || ':' || e.to_id],
			       e.to_kind, e.to_id
			FROM onto_edges e
			WHERE e.workspace_id = $1 AND e.from_kind = $2 AND e.from_id = $3
			UNION ALL
			SELECT w.depth + 1, e.id,
			       w.visited || (e.to_kind || ':' || e.to_id),
			       e.to_kind, e.to_id
			FROM walk w
			JOIN onto_edges e
			  ON e.workspace_id = $1 AND e.from_kind = w.cur_kind AND e.from_id = w.cur_id
			WHERE w.depth < $4
			  AND NOT ((e.to_kind || ':' || e.to_id) = ANY(w.visited))
		)
		SELECT DISTINCT ON (w.edge_id)
		       w.depth, e.workspace_id, e.id, e.from_kind, e.from_id, e.to_kind, e.to_id,
		       e.kind, e.status, e.provenance, e.confidence, e.evidence_ref, e.target_hash,
		       e.metadata, e.created_at, e.updated_at
		FROM walk w
		JOIN onto_edges e ON e.workspace_id = $1 AND e.id = w.edge_id
		ORDER BY w.edge_id, w.depth ASC`
	} else {
		query = `
		WITH RECURSIVE walk (depth, edge_id, visited, cur_kind, cur_id) AS (
			SELECT 1, e.id,
			       ARRAY[e.to_kind || ':' || e.to_id, e.from_kind || ':' || e.from_id],
			       e.from_kind, e.from_id
			FROM onto_edges e
			WHERE e.workspace_id = $1 AND e.to_kind = $2 AND e.to_id = $3
			UNION ALL
			SELECT w.depth + 1, e.id,
			       w.visited || (e.from_kind || ':' || e.from_id),
			       e.from_kind, e.from_id
			FROM walk w
			JOIN onto_edges e
			  ON e.workspace_id = $1 AND e.to_kind = w.cur_kind AND e.to_id = w.cur_id
			WHERE w.depth < $4
			  AND NOT ((e.from_kind || ':' || e.from_id) = ANY(w.visited))
		)
		SELECT DISTINCT ON (w.edge_id)
		       w.depth, e.workspace_id, e.id, e.from_kind, e.from_id, e.to_kind, e.to_id,
		       e.kind, e.status, e.provenance, e.confidence, e.evidence_ref, e.target_hash,
		       e.metadata, e.created_at, e.updated_at
		FROM walk w
		JOIN onto_edges e ON e.workspace_id = $1 AND e.id = w.edge_id
		ORDER BY w.edge_id, w.depth ASC`
	}

	rows, err := r.pool.Query(ctx, query, workspaceID, string(rootKind), rootID, maxDepth)
	if err != nil {
		return nil, fmt.Errorf("ontology: walk %s lineage: %w", direction, err)
	}
	defer rows.Close()

	var hops []domain.LineageHop
	for rows.Next() {
		var depth int
		var e domain.OntologyEdge
		var fromKind, toKind, relKind, status, prov string
		var metaRaw []byte
		if err := rows.Scan(
			&depth, &e.WorkspaceID, &e.ID, &fromKind, &e.FromID, &toKind, &e.ToID,
			&relKind, &status, &prov, &e.Confidence, &e.EvidenceRef, &e.TargetHash,
			&metaRaw, &e.CreatedAt, &e.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("ontology: scan lineage hop: %w", err)
		}
		e.FromKind = domain.EndpointKind(fromKind)
		e.ToKind = domain.EndpointKind(toKind)
		e.Kind = domain.RelationKind(relKind)
		e.Status = domain.LifecycleStatus(status)
		e.Provenance = domain.Provenance(prov)
		e.Metadata = unmarshalStringMap(metaRaw)
		hops = append(hops, domain.LineageHop{Depth: depth, Direction: direction, Edge: e})
	}
	return hops, rows.Err()
}

func (r *PgOntologyRepo) Summary(ctx context.Context, workspaceID string) (domain.Summary, error) {
	sum := domain.Summary{
		WorkspaceID: workspaceID,
		NodesByKind: make(map[domain.NodeKind]int),
		NodesByStat: make(map[string]int),
		EdgesByKind: make(map[string]int),
		EdgesByStat: make(map[string]int),
	}

	nRows, err := r.pool.Query(ctx, `
		SELECT kind, status, count(*)
		FROM onto_nodes
		WHERE workspace_id = $1
		GROUP BY kind, status
	`, workspaceID)
	if err != nil {
		return domain.Summary{}, fmt.Errorf("ontology: summary nodes: %w", err)
	}
	defer nRows.Close()
	for nRows.Next() {
		var kind, status string
		var cnt int
		if err := nRows.Scan(&kind, &status, &cnt); err != nil {
			return domain.Summary{}, err
		}
		sum.TotalNodes += cnt
		sum.NodesByKind[domain.NodeKind(kind)] += cnt
		sum.NodesByStat[status] += cnt
	}
	if err := nRows.Err(); err != nil {
		return domain.Summary{}, err
	}

	eRows, err := r.pool.Query(ctx, `
		SELECT kind, status, count(*)
		FROM onto_edges
		WHERE workspace_id = $1
		GROUP BY kind, status
	`, workspaceID)
	if err != nil {
		return domain.Summary{}, fmt.Errorf("ontology: summary edges: %w", err)
	}
	defer eRows.Close()
	for eRows.Next() {
		var kind, status string
		var cnt int
		if err := eRows.Scan(&kind, &status, &cnt); err != nil {
			return domain.Summary{}, err
		}
		sum.TotalEdges += cnt
		sum.EdgesByKind[kind] += cnt
		sum.EdgesByStat[status] += cnt
		if status == string(domain.StatusDrifted) {
			sum.Drifted += cnt
		}
	}
	return sum, eRows.Err()
}
