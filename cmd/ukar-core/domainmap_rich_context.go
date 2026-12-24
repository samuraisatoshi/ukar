package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

type richEntityContextBridge struct {
	pool    *pgxpool.Pool
	relRepo domainmap.RelationReader
	ontoSvc *ontoapp.Service
}

func newRichEntityContextBridge(pool *pgxpool.Pool, relRepo domainmap.RelationReader, ontoSvc *ontoapp.Service) *richEntityContextBridge {
	return &richEntityContextBridge{pool: pool, relRepo: relRepo, ontoSvc: ontoSvc}
}

func (b *richEntityContextBridge) EnrichEntities(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (map[string]domainmap.RichEntityContext, error) {
	out := make(map[string]domainmap.RichEntityContext, len(entities))
	if b == nil || workspaceID == "" || len(entities) == 0 {
		return out, nil
	}
	want := make(map[string]struct{}, len(entities))
	for _, e := range entities {
		want[e.FQN] = struct{}{}
	}

	// 1. Call-graph neighbors.
	if b.relRepo != nil {
		if rels, err := b.relRepo.List(ctx, workspaceID); err == nil {
			for _, r := range rels {
				if r.Kind != domainmap.RelationKindCalls {
					continue
				}
				if _, ok := want[r.From]; ok {
					rc := out[r.From]
					rc.Calls = append(rc.Calls, r.To)
					out[r.From] = rc
				}
				if _, ok := want[r.To]; ok {
					rc := out[r.To]
					rc.CalledBy = append(rc.CalledBy, r.From)
					out[r.To] = rc
				}
			}
		}
	}

	// 2. Security roles overlay.
	if b.pool != nil {
		rows, err := b.pool.Query(ctx, `SELECT fqn, role FROM dm_entity_roles WHERE workspace_id = $1`, workspaceID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var fqn, role string
				if scanErr := rows.Scan(&fqn, &role); scanErr != nil {
					continue
				}
				if _, ok := want[fqn]; ok {
					rc := out[fqn]
					rc.SecurityRoles = append(rc.SecurityRoles, role)
					out[fqn] = rc
				}
			}
		}
	}

	// 3. Linked ontology nodes (direct + 2-hop via Lineage).
	if b.ontoSvc != nil {
		edges, err := b.ontoSvc.ListEdges(ctx, workspaceID, ontodomain.EdgeFilter{Limit: 5000})
		if err == nil {
			linked := make(map[string]struct{})
			for _, e := range edges {
				if e.FromKind == ontodomain.EndpointCodeEntity {
					if _, ok := want[e.FromID]; ok {
						linked[e.FromID] = struct{}{}
					}
				}
				if e.ToKind == ontodomain.EndpointCodeEntity {
					if _, ok := want[e.ToID]; ok {
						linked[e.ToID] = struct{}{}
					}
				}
			}
			for fqn := range linked {
				lin, lerr := b.ontoSvc.Lineage(ctx, workspaceID, ontodomain.EndpointCodeEntity, fqn, ontodomain.DirectionBoth, 2)
				if lerr != nil {
					continue
				}
				rc := out[fqn]
				for _, n := range lin.Nodes {
					switch n.Kind {
					case ontodomain.NodeCapability:
						rc.Capabilities = append(rc.Capabilities, n.ID)
					case ontodomain.NodeBusinessRule:
						rc.RuleIDs = append(rc.RuleIDs, n.ID)
						if n.Title != "" {
							rc.RuleTitles = append(rc.RuleTitles, n.Title)
						}
					case ontodomain.NodeInvariant:
						rc.InvariantIDs = append(rc.InvariantIDs, n.ID)
					case ontodomain.NodeObjective:
						if n.Title != "" {
							rc.ObjectiveTitles = append(rc.ObjectiveTitles, n.Title)
						}
					case ontodomain.NodeProblem:
						rc.ProblemIDs = append(rc.ProblemIDs, n.ID)
						if n.Title != "" {
							rc.ProblemTitles = append(rc.ProblemTitles, n.Title)
						}
					}
				}
				out[fqn] = rc
			}
		}
	}

	return out, nil
}

func (b *richEntityContextBridge) ListOntologyDocs(ctx context.Context, workspaceID string) ([]dmapp.OntologyRAGNode, error) {
	if b == nil || b.ontoSvc == nil || workspaceID == "" {
		return nil, nil
	}
	nodes, err := b.ontoSvc.QueryNodes(ctx, workspaceID, ontodomain.NodeFilter{Limit: 2000})
	if err != nil {
		return nil, err
	}
	out := make([]dmapp.OntologyRAGNode, 0, len(nodes))
	for _, n := range nodes {
		item := dmapp.OntologyRAGNode{
			ID:          n.ID,
			WorkspaceID: n.WorkspaceID,
			Kind:        string(n.Kind),
			Title:       n.Title,
			Description: n.Description,
			Status:      string(n.Status),
			Criticality: string(n.Criticality),
		}
		switch n.Kind {
		case ontodomain.NodeCapability:
			item.Capability = n.ID
		case ontodomain.NodeBusinessRule:
			item.RuleIDs = []string{n.ID}
		case ontodomain.NodeInvariant:
			item.InvariantIDs = []string{n.ID}
		case ontodomain.NodeProblem:
			item.ProblemIDs = []string{n.ID}
		}
		out = append(out, item)
	}
	return out, nil
}

type hybridDomainMapAdapter struct {
	hs vector.HybridSearcher
}

func (a hybridDomainMapAdapter) SearchDomainMapHybrid(
	ctx context.Context,
	workspaceID, queryText string,
	queryVec []float32,
	k int,
) ([]domainmap.DomainMapSearchResult, error) {
	matches, err := a.hs.SearchHybrid(ctx, vector.HybridQuery{
		WorkspaceID:    workspaceID,
		Namespace:      "code",
		QueryText:      queryText,
		QueryVector:    queryVec,
		MetadataFilter: map[string]string{"domain_map": "true"},
		K:              k,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domainmap.DomainMapSearchResult, 0, len(matches))
	for _, m := range matches {
		eid := m.Metadata[domainmap.CorpusEntityIDKey]
		if eid == "" {
			eid = m.Metadata["onto_node_id"]
		}
		if eid == "" {
			eid = m.ID
		}
		out = append(out, domainmap.DomainMapSearchResult{
			EntityID:    eid,
			WorkspaceID: workspaceID,
			Content:     m.Metadata[domainmap.CorpusChunkTextKey],
			Score:       m.Score,
		})
	}
	return out, nil
}
