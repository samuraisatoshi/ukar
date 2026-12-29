package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func buildContextPackService(
	pool *pgxpool.Pool,
	ontoSvc *ontoapp.Service,
	relRepo domainmap.RelationReader,
	fedSvc *ragapp.FederatedKnowledgeService,
	episodic ragapp.PackEpisodicReader,
) *ragapp.ContextPackService {
	adapter := &contextPackAdapter{
		pool:    pool,
		ontoSvc: ontoSvc,
		relRepo: relRepo,
		fedSvc:  fedSvc,
	}
	return ragapp.NewContextPackService(ragapp.ContextPackPorts{
		Cards:     adapter,
		Ontology:  adapter,
		Blast:     adapter,
		KB:        adapter,
		Knowledge: adapter,
		Episodic:  episodic,
	})
}

type contextPackAdapter struct {
	pool    *pgxpool.Pool
	ontoSvc *ontoapp.Service
	relRepo domainmap.RelationReader
	fedSvc  *ragapp.FederatedKnowledgeService
}

func (a *contextPackAdapter) LoadCardPackItems(ctx context.Context, ws, cardID string) ([]domrag.PackItem, error) {
	if a.pool == nil {
		return nil, nil
	}
	var id, title, desc, status string
	err := a.pool.QueryRow(ctx,
		`SELECT id, title, description, status FROM kb_cards WHERE workspace_id = $1 AND id = $2`,
		ws, cardID,
	).Scan(&id, &title, &desc, &status)
	if err != nil {
		return nil, err
	}
	return []domrag.PackItem{{
		ID:          id,
		Category:    "decision",
		Title:       title,
		Content:     fmt.Sprintf("[%s] %s — %s", status, title, desc),
		EvidenceRef: "card:" + id,
		Priority:    85,
	}}, nil
}

func (a *contextPackAdapter) LoadOntologyPackItems(ctx context.Context, ws, rootID string, isSymbol bool) ([]domrag.PackItem, error) {
	if a.ontoSvc == nil {
		return nil, nil
	}
	rk := ontodomain.EndpointOntology
	if isSymbol {
		rk = ontodomain.EndpointCodeEntity
	}
	lin, err := a.ontoSvc.Lineage(ctx, ws, rk, rootID, ontodomain.DirectionBoth, 2)
	if err != nil {
		return nil, err
	}
	out := make([]domrag.PackItem, 0, len(lin.Nodes))
	for _, n := range lin.Nodes {
		if n.Status == ontodomain.StatusDeprecated {
			continue
		}
		cat, prio := mapOntoCategory(n.Kind)
		out = append(out, domrag.PackItem{
			ID:          n.ID,
			Category:    cat,
			Title:       n.Title,
			Content:     fmt.Sprintf("%s %s: %s — %s [%s]", n.Kind, n.ID, n.Title, n.Description, n.Status),
			EvidenceRef: "ontology:" + n.ID,
			Priority:    prio,
		})
	}
	return out, nil
}

func (a *contextPackAdapter) LoadBlastRadiusItems(ctx context.Context, ws, symbol string) ([]domrag.PackItem, error) {
	if a.relRepo == nil {
		return nil, nil
	}
	rels, err := a.relRepo.List(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]domrag.PackItem, 0)
	for _, r := range rels {
		if r.To != symbol {
			continue
		}
		out = append(out, domrag.PackItem{
			ID:          "blast:" + r.From,
			Category:    "blast_radius",
			Title:       r.From,
			Content:     fmt.Sprintf("%s -[%s]-> %s", r.From, r.Kind, r.To),
			EvidenceRef: "rel:" + r.From + "->" + r.To,
			Priority:    60,
		})
	}
	return out, nil
}

func (a *contextPackAdapter) LoadKBPackItems(ctx context.Context, ws, query string) ([]domrag.PackItem, error) {
	if a.pool == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	rows, err := a.pool.Query(ctx,
		`SELECT id, problem, solution FROM workspace_kb
		 WHERE workspace_id = $1 AND search_vector @@ plainto_tsquery('english', $2)
		 ORDER BY ts_rank(search_vector, plainto_tsquery('english', $2)) DESC
		 LIMIT 5`,
		ws, query,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domrag.PackItem
	for rows.Next() {
		var id, problem, solution string
		if rows.Scan(&id, &problem, &solution) == nil {
			out = append(out, domrag.PackItem{
				ID:          "kb:" + id,
				Category:    "kb_lesson",
				Title:       problem,
				Content:     problem + " -> " + solution,
				EvidenceRef: "kb:" + id,
				Priority:    55,
			})
		}
	}
	return out, rows.Err()
}

func (a *contextPackAdapter) SearchPackItems(ctx context.Context, ws, query string, maxTokens int) ([]domrag.PackItem, error) {
	if a.fedSvc == nil || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	sg, err := a.fedSvc.Search(ctx, ragapp.KnowledgeSearchRequest{
		WorkspaceID: ws,
		Query:       query,
		MaxHops:     1,
		K:           8,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domrag.PackItem, 0, len(sg.Nodes))
	for _, n := range sg.Nodes {
		cat := "kb_lesson"
		prio := 50
		switch n.Namespace {
		case "ontology":
			cat, prio = mapOntoCategory(ontodomain.NodeKind(n.Kind))
		case "code":
			cat, prio = "code_entity", 70
		}
		out = append(out, domrag.PackItem{
			ID:          n.ID,
			Category:    cat,
			Title:       n.Title,
			Content:     n.Content,
			EvidenceRef: n.Namespace + ":" + n.ID,
			Priority:    prio,
			TokenCount:  n.TokenCount,
		})
	}
	return out, nil
}

func mapOntoCategory(k ontodomain.NodeKind) (string, int) {
	switch k {
	case ontodomain.NodeObjective:
		return "objective", 100
	case ontodomain.NodeProblem:
		return "problem", 100
	case ontodomain.NodeBusinessRule, ontodomain.NodeInvariant, ontodomain.NodeConstraint:
		return "business_rule", 90
	case ontodomain.NodeDecision:
		return "decision", 80
	default:
		return "kb_lesson", 50
	}
}
