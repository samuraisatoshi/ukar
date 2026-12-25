package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type workspaceRootReader interface {
	FindByID(ctx context.Context, id string) (*wsdomain.Workspace, error)
}

type ontologySprint6Adapter struct {
	pool    *pgxpool.Pool
	ontoSvc *ontoapp.Service
	wsRepo  workspaceRootReader
}

func newOntologySprint6Adapter(pool *pgxpool.Pool, ontoSvc *ontoapp.Service, wsRepos ...workspaceRootReader) *ontologySprint6Adapter {
	if ontoSvc == nil {
		return nil
	}
	var wr workspaceRootReader
	if len(wsRepos) > 0 {
		wr = wsRepos[0]
	}
	return &ontologySprint6Adapter{pool: pool, ontoSvc: ontoSvc, wsRepo: wr}
}

// CheckSemanticConformance implements dmapp.SemanticConformanceReader.
func (a *ontologySprint6Adapter) CheckSemanticConformance(ctx context.Context, workspaceID string) ([]domainmap.ConformanceResult, error) {
	var results []domainmap.ConformanceResult
	edges, err := a.ontoSvc.ListEdges(ctx, workspaceID, ontodomain.EdgeFilter{Limit: 5000})
	if err != nil {
		return nil, err
	}
	nodes, err := a.ontoSvc.QueryNodes(ctx, workspaceID, ontodomain.NodeFilter{Limit: 2000})
	if err != nil {
		return nil, err
	}

	mappedEntities := make(map[string]struct{})
	enforcedOrVerified := make(map[string]bool)
	var drifted []string
	for _, e := range edges {
		if e.ToKind == ontodomain.EndpointCodeEntity {
			mappedEntities[e.ToID] = struct{}{}
		}
		if e.FromKind == ontodomain.EndpointCodeEntity {
			mappedEntities[e.FromID] = struct{}{}
		}
		if e.Kind == ontodomain.RelEnforcedBy || e.Kind == ontodomain.RelVerifiedBy {
			enforcedOrVerified[e.FromID] = true
		}
		if e.Status == ontodomain.StatusDrifted {
			drifted = append(drifted, e.ID)
		}
	}

	// Rule 1: critical security-role entities should map to at least one ontology edge.
	var unmappedRoles []domainmap.Violation
	if a.pool != nil {
		rows, rerr := a.pool.Query(ctx, `SELECT DISTINCT fqn FROM dm_entity_roles WHERE workspace_id = $1 AND role IN ('http_handler','db_access','secret_read') LIMIT 200`, workspaceID)
		if rerr == nil {
			defer rows.Close()
			for rows.Next() {
				var fqn string
				if rows.Scan(&fqn) == nil {
					if _, ok := mappedEntities[fqn]; !ok {
						unmappedRoles = append(unmappedRoles, domainmap.Violation{FQN: fqn, Message: "critical role entity has no ontology edge"})
					}
				}
			}
		}
	}
	results = append(results, domainmap.ConformanceResult{
		Rule:       "onto-critical-security-roles-mapped",
		Passed:     len(unmappedRoles) == 0,
		Violations: unmappedRoles,
	})

	// Rule 2: active business rules & invariants should have enforced_by/verified_by and zero drift.
	var ruleViolations []domainmap.Violation
	for _, n := range nodes {
		if (n.Kind == ontodomain.NodeBusinessRule || n.Kind == ontodomain.NodeInvariant) && n.Status != ontodomain.StatusDeprecated {
			if !enforcedOrVerified[n.ID] {
				ruleViolations = append(ruleViolations, domainmap.Violation{FQN: n.ID, Message: "missing enforced_by/verified_by edge"})
			}
		}
	}
	for _, id := range drifted {
		ruleViolations = append(ruleViolations, domainmap.Violation{FQN: id, Message: "edge is drifted"})
	}
	results = append(results, domainmap.ConformanceResult{
		Rule:       "onto-rules-enforced-and-verified",
		Passed:     len(ruleViolations) == 0,
		Violations: ruleViolations,
	})
	return results, nil
}

// CheckCardCompleteness implements kbapp.OntologyGatePort.
// Checks declared criteria RuleIDs plus scope/diff-derived rule metadata
// that remain drifted or planned with criticality=critical.
func (a *ontologySprint6Adapter) CheckCardCompleteness(ctx context.Context, workspaceID string, card kanban.Card) ([]string, error) {
	var missing []string
	for _, ruleID := range cardRuleIDsForGate(card) {
		node, err := a.ontoSvc.GetNode(ctx, workspaceID, ruleID)
		if err != nil {
			continue
		}
		if node.Status == ontodomain.StatusDrifted {
			missing = append(missing, fmt.Sprintf("%s is drifted", node.ID))
		} else if node.Criticality == ontodomain.CriticalityCritical && node.Status == ontodomain.StatusPlanned {
			missing = append(missing, fmt.Sprintf("critical rule %s is still planned", node.ID))
		}
	}
	return missing, nil
}

// ClearCardDrift transitions drifted edges referencing card criteria or derived rules to verified.
func (a *ontologySprint6Adapter) ClearCardDrift(ctx context.Context, workspaceID string, card kanban.Card) (int, error) {
	ids := cardRuleIDsForGate(card)
	if len(ids) == 0 {
		return 0, nil
	}
	ruleSet := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		ruleSet[id] = struct{}{}
	}
	drifted, err := a.ontoSvc.ListDrifted(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	cleared := 0
	for _, e := range drifted {
		if _, ok := ruleSet[e.FromID]; ok {
			if uerr := a.ontoSvc.UpdateEdgeStatus(ctx, workspaceID, e.ID, ontodomain.StatusVerified, e.TargetHash); uerr == nil {
				cleared++
			}
		}
	}
	return cleared, nil
}

func cardRuleIDsForGate(card kanban.Card) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		id := strings.TrimSpace(raw)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, cr := range card.Criteria {
		add(cr.RuleID)
	}
	if card.Metadata != nil {
		for _, key := range []string{"derived_rule_refs", kanban.MetaRuleRefs} {
			for _, id := range strings.Split(card.Metadata[key], ",") {
				add(id)
			}
		}
	}
	return out
}

// AntagonistContext collects active rules, invariants, and constraints for symbols.
func (a *ontologySprint6Adapter) AntagonistContext(ctx context.Context, workspaceID string, symbols []string) (string, error) {
	var lines []string
	seen := make(map[string]struct{})
	for _, sym := range symbols {
		lin, err := a.ontoSvc.Lineage(ctx, workspaceID, ontodomain.EndpointCodeEntity, sym, ontodomain.DirectionBoth, 2)
		if err != nil {
			continue
		}
		for _, n := range lin.Nodes {
			if n.Status == ontodomain.StatusDeprecated {
				continue
			}
			if _, dup := seen[n.ID]; dup {
				continue
			}
			if n.Kind == ontodomain.NodeBusinessRule || n.Kind == ontodomain.NodeInvariant || n.Kind == ontodomain.NodeConstraint {
				seen[n.ID] = struct{}{}
				lines = append(lines, fmt.Sprintf("- [%s] %s: %s", n.Kind, n.ID, n.Title))
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

// BootstrapSource implementation backed by Postgres tables.
func (a *ontologySprint6Adapter) ListEpics(ctx context.Context, ws string) ([]ontoapp.BootstrapItem, error) {
	return a.queryItems(ctx, `SELECT id, title, description FROM kb_epics WHERE workspace_id = $1 LIMIT 500`, ws)
}
func (a *ontologySprint6Adapter) ListCards(ctx context.Context, ws string) ([]ontoapp.BootstrapItem, error) {
	return a.queryItems(ctx, `SELECT id, title, description FROM kb_cards WHERE workspace_id = $1 LIMIT 500`, ws)
}
func (a *ontologySprint6Adapter) ListKBEntries(ctx context.Context, ws string) ([]ontoapp.BootstrapItem, error) {
	return a.queryItems(ctx, `SELECT id, problem, solution FROM workspace_kb WHERE workspace_id = $1 LIMIT 500`, ws)
}

func (a *ontologySprint6Adapter) queryItems(ctx context.Context, q, ws string) ([]ontoapp.BootstrapItem, error) {
	if a.pool == nil {
		return nil, nil
	}
	rows, err := a.pool.Query(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ontoapp.BootstrapItem
	for rows.Next() {
		var id, title, desc string
		if rows.Scan(&id, &title, &desc) == nil {
			out = append(out, ontoapp.BootstrapItem{ID: id, Title: title, Description: desc, Status: ontodomain.StatusImplemented})
		}
	}
	return out, rows.Err()
}
