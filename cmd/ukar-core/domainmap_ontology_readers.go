package main

import (
	"context"
	"path"
	"sort"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

var (
	_ dmapp.OntologyImpactReader        = (*dmOntologyAdapter)(nil)
	_ dmapp.OntologyBriefReader         = (*dmOntologyAdapter)(nil)
	_ dmapp.StructuredCorrelationReader = (*dmOntologyAdapter)(nil)
)

// ResolveBusinessImpact walks ontology lineage for all supplied code FQNs and
// groups affected rules, invariants, objectives, capabilities, problems, decisions,
// verification targets, and ICG infrastructure targets.
func (a *dmOntologyAdapter) ResolveBusinessImpact(ctx context.Context, workspaceID string, fqns []string) (*dmapp.BusinessImpact, error) {
	if a == nil || a.svc == nil || workspaceID == "" || len(fqns) == 0 {
		return nil, nil
	}
	nodes := make(map[string]ontodomain.OntologyNode)
	verif := make(map[string]struct{})
	icgs := make(map[string]struct{})

	for _, fqn := range fqns {
		lin, err := a.svc.Lineage(ctx, workspaceID, ontodomain.EndpointCodeEntity, fqn, ontodomain.DirectionBoth, 3)
		if err != nil {
			continue
		}
		for id, n := range lin.Nodes {
			nodes[id] = n
		}
		for _, hop := range lin.Hops {
			e := hop.Edge
			if e.Kind == ontodomain.RelVerifiedBy && e.ToKind == ontodomain.EndpointCodeEntity {
				verif[e.ToID] = struct{}{}
			}
			if e.ToKind == ontodomain.EndpointICGEntity {
				icgs[e.ToID] = struct{}{}
			}
		}
	}
	if len(nodes) == 0 && len(verif) == 0 && len(icgs) == 0 {
		return nil, nil
	}

	out := &dmapp.BusinessImpact{}
	for _, n := range sortedOntoNodes(nodes) {
		ref := dmapp.OntologyRef{
			ID:          n.ID,
			Kind:        string(n.Kind),
			Title:       n.Title,
			Status:      string(n.Status),
			Criticality: string(n.Criticality),
		}
		switch n.Kind {
		case ontodomain.NodeBusinessRule:
			out.BusinessRules = append(out.BusinessRules, ref)
		case ontodomain.NodeInvariant:
			out.Invariants = append(out.Invariants, ref)
		case ontodomain.NodeObjective:
			out.Objectives = append(out.Objectives, ref)
		case ontodomain.NodeCapability:
			out.Capabilities = append(out.Capabilities, ref)
		case ontodomain.NodeProblem:
			out.Problems = append(out.Problems, ref)
		case ontodomain.NodeDecision:
			out.Decisions = append(out.Decisions, ref)
		}
	}
	out.VerificationTargets = sortedStringSet(verif)
	out.ICGTargets = sortedStringSet(icgs)
	return out, nil
}

// WorkspaceOntologyBrief computes aggregate ontology counts and unmapped critical symbols.
func (a *dmOntologyAdapter) WorkspaceOntologyBrief(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (*dmapp.OntologyBriefSummary, error) {
	if a == nil || a.svc == nil || workspaceID == "" {
		return nil, nil
	}
	sum, err := a.svc.Summary(ctx, workspaceID)
	if err != nil || sum.TotalNodes == 0 {
		return nil, nil
	}
	edges, _ := a.svc.ListEdges(ctx, workspaceID, ontodomain.EdgeFilter{Limit: 1000})
	mappedFQNs := make(map[string]struct{})
	for _, e := range edges {
		if e.FromKind == ontodomain.EndpointCodeEntity {
			mappedFQNs[e.FromID] = struct{}{}
		}
		if e.ToKind == ontodomain.EndpointCodeEntity {
			mappedFQNs[e.ToID] = struct{}{}
		}
	}
	unmappedCritical := 0
	for _, ent := range entities {
		if ent.Kind != domainmap.EntityKindFunc && ent.Kind != domainmap.EntityKindMethod && ent.Kind != domainmap.EntityKindStruct && ent.Kind != domainmap.EntityKindInterface {
			continue
		}
		if _, ok := mappedFQNs[ent.FQN]; !ok {
			unmappedCritical++
		}
	}

	byKind := make(map[string]int, len(sum.NodesByKind))
	for k, v := range sum.NodesByKind {
		byKind[string(k)] = v
	}
	return &dmapp.OntologyBriefSummary{
		TotalNodes:              sum.TotalNodes,
		TotalEdges:              sum.TotalEdges,
		DriftedEdges:            sum.Drifted,
		NodesByKind:             byKind,
		EdgesByStatus:           sum.EdgesByStat,
		MappedCodeEntities:      len(mappedFQNs),
		UnmappedCriticalSymbols: unmappedCritical,
	}, nil
}

// CardOntologySummary resolves business lineage for the entities touched by a card-context request.
func (a *dmOntologyAdapter) CardOntologySummary(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (*dmapp.BusinessImpact, error) {
	fqns := make([]string, 0, len(entities))
	for _, e := range entities {
		if e.FQN != "" {
			fqns = append(fqns, e.FQN)
		}
	}
	return a.ResolveBusinessImpact(ctx, workspaceID, fqns)
}

// LinkedDocIDsByPackage maps package directory paths to structured epic/card/cardtask IDs
// linked through ontology edges (code_entity <-> ontology <-> kanban_epic/card/cardtask).
func (a *dmOntologyAdapter) LinkedDocIDsByPackage(ctx context.Context, workspaceID string) (map[string][]string, error) {
	if a == nil || a.svc == nil || a.entities == nil || workspaceID == "" {
		return nil, nil
	}
	entities, err := a.entities.List(ctx, workspaceID)
	if err != nil || len(entities) == 0 {
		return nil, err
	}
	edges, err := a.svc.ListEdges(ctx, workspaceID, ontodomain.EdgeFilter{Limit: 2000})
	if err != nil || len(edges) == 0 {
		return nil, err
	}

	pkgByFQN := make(map[string]string, len(entities))
	for _, ent := range entities {
		if ent.File != "" {
			pkgByFQN[ent.FQN] = path.Dir(ent.File)
		} else if ent.Package != "" {
			pkgByFQN[ent.FQN] = ent.Package
		}
	}

	docsByOnto := make(map[string][]string)
	codeByOnto := make(map[string][]string)
	for _, e := range edges {
		if isKanbanDocEndpoint(e.FromKind) && e.ToKind == ontodomain.EndpointOntology {
			docsByOnto[e.ToID] = append(docsByOnto[e.ToID], e.FromID)
		}
		if e.FromKind == ontodomain.EndpointOntology && isKanbanDocEndpoint(e.ToKind) {
			docsByOnto[e.FromID] = append(docsByOnto[e.FromID], e.ToID)
		}
		if e.FromKind == ontodomain.EndpointOntology && e.ToKind == ontodomain.EndpointCodeEntity {
			codeByOnto[e.FromID] = append(codeByOnto[e.FromID], e.ToID)
		}
		if e.FromKind == ontodomain.EndpointCodeEntity && e.ToKind == ontodomain.EndpointOntology {
			codeByOnto[e.ToID] = append(codeByOnto[e.ToID], e.FromID)
		}
	}

	out := make(map[string][]string)
	seen := make(map[string]map[string]struct{})
	for ontoID, docs := range docsByOnto {
		fqns := codeByOnto[ontoID]
		for _, fqn := range fqns {
			pkg := pkgByFQN[fqn]
			if pkg == "" {
				continue
			}
			if seen[pkg] == nil {
				seen[pkg] = make(map[string]struct{})
			}
			for _, docID := range docs {
				if _, dup := seen[pkg][docID]; dup {
					continue
				}
				seen[pkg][docID] = struct{}{}
				out[pkg] = append(out[pkg], docID)
			}
		}
	}
	return out, nil
}

func isKanbanDocEndpoint(k ontodomain.EndpointKind) bool {
	return k == ontodomain.EndpointKanbanEpic || k == ontodomain.EndpointKanbanCard || k == ontodomain.EndpointCardTask
}

func sortedOntoNodes(m map[string]ontodomain.OntologyNode) []ontodomain.OntologyNode {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]ontodomain.OntologyNode, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func sortedStringSet(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
