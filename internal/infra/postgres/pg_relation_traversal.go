package postgres

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Traversal rules: obsidian-vault/13-Formal-Specs/CD-DOMAINMAP-INVARIANTS-BLAST/report.md.
// Breadth-first walk: each node is expanded once, the seed is never in the result.

// Descendants returns one edge for each node reachable forward from fqn within maxDepth hops.
// The edge is the first edge that reaches the node at its minimum distance.
func (r *PgRelationRepo) Descendants(
	ctx context.Context,
	workspaceID, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]domainmap.Relation, error) {
	const q = `
SELECT DISTINCT ON (r.to_fqn) r.workspace_id, r.from_fqn, r.to_fqn, r.kind, r.confidence, r.metadata
FROM dm_relations r
WHERE r.workspace_id = $1
  AND r.from_fqn = ANY($2::text[])
  AND NOT (r.to_fqn = ANY($3::text[]))
  AND (array_length($4::text[], 1) IS NULL OR r.kind = ANY($4::text[]))
ORDER BY r.to_fqn, r.from_fqn, r.kind`
	fetch := r.levelFetch(q, workspaceID, kinds)
	out, err := breadthFirst(ctx, fqn, maxDepth, fetch, func(rel domainmap.Relation) string { return rel.To })
	if err != nil {
		return nil, fmt.Errorf("pg_relation_repo: descendants ws=%q fqn=%q: %w", workspaceID, fqn, err)
	}
	return out, nil
}

// Ancestors returns one edge for each node that reaches fqn within maxDepth hops.
// It is the backward walk of Descendants, with the same rules.
func (r *PgRelationRepo) Ancestors(
	ctx context.Context,
	workspaceID, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]domainmap.Relation, error) {
	const q = `
SELECT DISTINCT ON (r.from_fqn) r.workspace_id, r.from_fqn, r.to_fqn, r.kind, r.confidence, r.metadata
FROM dm_relations r
WHERE r.workspace_id = $1
  AND r.to_fqn = ANY($2::text[])
  AND NOT (r.from_fqn = ANY($3::text[]))
  AND (array_length($4::text[], 1) IS NULL OR r.kind = ANY($4::text[]))
ORDER BY r.from_fqn, r.to_fqn, r.kind`
	fetch := r.levelFetch(q, workspaceID, kinds)
	out, err := breadthFirst(ctx, fqn, maxDepth, fetch, func(rel domainmap.Relation) string { return rel.From })
	if err != nil {
		return nil, fmt.Errorf("pg_relation_repo: ancestors ws=%q fqn=%q: %w", workspaceID, fqn, err)
	}
	return out, nil
}

// levelFetch binds one level query: the edges from the frontier to nodes that are not visited.
func (r *PgRelationRepo) levelFetch(q, workspaceID string, kinds []domainmap.RelationKind) levelFetchFunc {
	var kindsArg []string
	for _, k := range kinds {
		kindsArg = append(kindsArg, string(k))
	}
	return func(ctx context.Context, frontier, visited []string) ([]domainmap.Relation, error) {
		return r.runRelationQuery(ctx, q, workspaceID, frontier, visited, kindsArg)
	}
}

// levelFetchFunc returns the edges that leave the frontier toward nodes not in visited.
type levelFetchFunc func(ctx context.Context, frontier, visited []string) ([]domainmap.Relation, error)

// breadthFirst walks level by level from seed. reached gives the node at the far end of an edge.
// Each node is in at most one frontier, so each node is expanded at most once.
func breadthFirst(
	ctx context.Context,
	seed string,
	maxDepth int,
	fetch levelFetchFunc,
	reached func(domainmap.Relation) string,
) ([]domainmap.Relation, error) {
	out := make([]domainmap.Relation, 0)
	visited := map[string]struct{}{seed: {}}
	visitedList := []string{seed}
	frontier := []string{seed}
	for depth := 1; depth <= maxDepth && len(frontier) > 0; depth++ {
		edges, err := fetch(ctx, frontier, visitedList)
		if err != nil {
			return nil, fmt.Errorf("level %d: %w", depth, err)
		}
		next := make([]string, 0, len(edges))
		for _, e := range edges {
			n := reached(e)
			if _, seen := visited[n]; seen {
				continue
			}
			visited[n] = struct{}{}
			visitedList = append(visitedList, n)
			next = append(next, n)
			out = append(out, e)
		}
		frontier = next
	}
	return out, nil
}
