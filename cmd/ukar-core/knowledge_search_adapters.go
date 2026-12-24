package main

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func buildFederatedKnowledgeService(
	pool *pgxpool.Pool,
	ragSvc *ragapp.Service,
	ontoSvc *ontoapp.Service,
	relRepo domainmap.RelationReader,
) *ragapp.FederatedKnowledgeService {
	expander := ragapp.NewGraphExpansionService(graphNeighborBridge{
		ontoSvc: ontoSvc,
		relRepo: relRepo,
	})
	reranker := ragapp.NewOptionalLLMReranker(nil, 0)
	return ragapp.NewFederatedKnowledgeService(
		expander,
		reranker,
		hybridNSSearcher{ns: "code", ragSvc: ragSvc},
		hybridNSSearcher{ns: "vault", ragSvc: ragSvc},
		hybridNSSearcher{ns: "contracts", ragSvc: ragSvc},
		ontologyNSSearcher{ontoSvc: ontoSvc},
		kbNSSearcher{pool: pool},
		oracleNSSearcher{ragSvc: ragSvc},
	)
}

type hybridNSSearcher struct {
	ns     string
	ragSvc *ragapp.Service
}

func (s hybridNSSearcher) Namespace() string { return s.ns }

func (s hybridNSSearcher) Search(ctx context.Context, req ragapp.KnowledgeSearchRequest) ([]domrag.EvidenceNode, error) {
	if s.ragSvc == nil {
		return nil, nil
	}
	var filter map[string]string
	if req.Capability != "" || req.Kind != "" {
		filter = map[string]string{}
		if req.Capability != "" {
			filter["capability"] = req.Capability
		}
		if req.Kind != "" && s.ns == "code" {
			filter["entity_kind"] = req.Kind
		}
	}
	res, err := s.ragSvc.SearchHybrid(ctx, req.WorkspaceID, s.ns, req.Query, filter, req.K)
	if err != nil {
		return nil, err
	}
	out := make([]domrag.EvidenceNode, 0, len(res))
	for _, r := range res {
		prov := domrag.ProvenanceExtracted
		if s.ns == "vault" || s.ns == "contracts" {
			prov = domrag.ProvenanceAuthored
		}
		id := r.Chunk.ID
		if r.Chunk.EntityFQN != "" {
			id = r.Chunk.EntityFQN
		} else if metaID := r.Chunk.Metadata["onto_node_id"]; metaID != "" {
			id = metaID
		}
		out = append(out, domrag.EvidenceNode{
			ID:         id,
			Namespace:  s.ns,
			Kind:       r.Chunk.Kind,
			Content:    r.Chunk.Text,
			Score:      float64(r.Score),
			Provenance: prov,
			Metadata:   r.Chunk.Metadata,
		})
	}
	return out, nil
}

type ontologyNSSearcher struct{ ontoSvc *ontoapp.Service }

func (s ontologyNSSearcher) Namespace() string { return "ontology" }

func (s ontologyNSSearcher) Search(ctx context.Context, req ragapp.KnowledgeSearchRequest) ([]domrag.EvidenceNode, error) {
	if s.ontoSvc == nil {
		return nil, nil
	}
	var filter ontodomain.NodeFilter
	if req.Kind != "" {
		filter.Kind = ontodomain.NodeKind(req.Kind)
	}
	filter.Limit = 200
	nodes, err := s.ontoSvc.QueryNodes(ctx, req.WorkspaceID, filter)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(req.Query)
	out := make([]domrag.EvidenceNode, 0, len(nodes))
	for _, n := range nodes {
		if req.Capability != "" && n.Kind == ontodomain.NodeCapability && n.ID != req.Capability {
			continue
		}
		hay := strings.ToLower(n.ID + " " + n.Title + " " + n.Description)
		if q != "" && !strings.Contains(hay, q) {
			continue
		}
		out = append(out, nodeToEvidence(n, 0))
		if len(out) >= req.K {
			break
		}
	}
	return out, nil
}

type kbNSSearcher struct{ pool *pgxpool.Pool }

func (s kbNSSearcher) Namespace() string { return "kb" }

func (s kbNSSearcher) Search(ctx context.Context, req ragapp.KnowledgeSearchRequest) ([]domrag.EvidenceNode, error) {
	if s.pool == nil {
		return nil, nil
	}
	const q = `
SELECT id, problem, solution, status
FROM workspace_kb
WHERE workspace_id = $1 AND search_vector @@ plainto_tsquery('pg_catalog.simple', $2)
LIMIT $3`
	rows, err := s.pool.Query(ctx, q, req.WorkspaceID, req.Query, req.K)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domrag.EvidenceNode
	for rows.Next() {
		var id, problem, solution, cat string
		if err := rows.Scan(&id, &problem, &solution, &cat); err != nil {
			return nil, err
		}
		out = append(out, domrag.EvidenceNode{
			ID:         "kb:" + id,
			Namespace:  "kb",
			Kind:       cat,
			Title:      problem,
			Content:    problem + " -> " + solution,
			Provenance: domrag.ProvenanceAuthored,
		})
	}
	return out, rows.Err()
}

type oracleNSSearcher struct{ ragSvc *ragapp.Service }

func (s oracleNSSearcher) Namespace() string { return "oracle" }

func (s oracleNSSearcher) Search(ctx context.Context, req ragapp.KnowledgeSearchRequest) ([]domrag.EvidenceNode, error) {
	if s.ragSvc == nil {
		return nil, nil
	}
	res, err := s.ragSvc.SearchOracle(ctx, req.Query, req.K)
	if err != nil {
		return nil, err
	}
	out := make([]domrag.EvidenceNode, 0, len(res))
	for _, r := range res {
		out = append(out, domrag.EvidenceNode{
			ID:         "oracle:" + r.Chunk.ID,
			Namespace:  "oracle",
			Kind:       "guide",
			Title:      r.Chunk.Metadata["guide"],
			Content:    r.Chunk.Text,
			Score:      float64(r.Score),
			Provenance: domrag.ProvenanceVerified,
		})
	}
	return out, nil
}

type graphNeighborBridge struct {
	ontoSvc *ontoapp.Service
	relRepo domainmap.RelationReader
}

func (b graphNeighborBridge) ExpandNeighbors(
	ctx context.Context,
	workspaceID string,
	seedIDs []string,
	maxHops int,
) ([]domrag.EvidenceNode, []domrag.EvidenceEdge, error) {
	var nodes []domrag.EvidenceNode
	var edges []domrag.EvidenceEdge

	if b.ontoSvc != nil {
		for _, id := range seedIDs {
			clean := strings.TrimPrefix(id, "onto:")
			for _, kind := range []ontodomain.EndpointKind{ontodomain.EndpointOntology, ontodomain.EndpointCodeEntity} {
				lin, err := b.ontoSvc.Lineage(ctx, workspaceID, kind, clean, ontodomain.DirectionBoth, maxHops)
				if err != nil || len(lin.Hops) == 0 {
					continue
				}
				for _, n := range lin.Nodes {
					nodes = append(nodes, nodeToEvidence(n, 1))
				}
				for _, h := range lin.Hops {
					e := h.Edge
					drifted := e.Status == ontodomain.StatusDrifted
					edges = append(edges, domrag.EvidenceEdge{
						FromID:   e.FromID,
						ToID:     e.ToID,
						Relation: string(e.Kind),
						Status:   string(e.Status),
						Drifted:  drifted,
					})
				}
			}
		}
	}

	if b.relRepo != nil && maxHops >= 1 {
		seedSet := make(map[string]struct{}, len(seedIDs))
		for _, id := range seedIDs {
			seedSet[id] = struct{}{}
		}
		if rels, err := b.relRepo.List(ctx, workspaceID); err == nil {
			for _, r := range rels {
				if r.Kind != domainmap.RelationKindCalls {
					continue
				}
				_, fromSeed := seedSet[r.From]
				_, toSeed := seedSet[r.To]
				if !fromSeed && !toSeed {
					continue
				}
				edges = append(edges, domrag.EvidenceEdge{
					FromID:   r.From,
					ToID:     r.To,
					Relation: string(r.Kind),
					Status:   "extracted",
				})
				other := r.To
				if !fromSeed {
					other = r.From
				}
				nodes = append(nodes, domrag.EvidenceNode{
					ID:         other,
					Namespace:  "code",
					Kind:       "symbol",
					Content:    other,
					Score:      0.01,
					Hop:        1,
					Provenance: domrag.ProvenanceExtracted,
				})
			}
		}
	}
	return nodes, edges, nil
}

func nodeToEvidence(n ontodomain.OntologyNode, hop int) domrag.EvidenceNode {
	prov := domrag.ProvenanceAuthored
	drifted := false
	switch n.Status {
	case ontodomain.StatusVerified:
		prov = domrag.ProvenanceVerified
	case ontodomain.StatusDrifted:
		prov = domrag.ProvenanceDrifted
		drifted = true
	case ontodomain.StatusPlanned:
		prov = domrag.ProvenanceInferred
	}
	return domrag.EvidenceNode{
		ID:         n.ID,
		Namespace:  "ontology",
		Kind:       string(n.Kind),
		Title:      n.Title,
		Content:    string(n.Kind) + " " + n.ID + ": " + n.Title + " — " + n.Description,
		Score:      0.015,
		Hop:        hop,
		Provenance: prov,
		Drifted:    drifted,
	}
}
