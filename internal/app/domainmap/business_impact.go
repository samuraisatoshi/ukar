package dmapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// BusinessImpact collects affected ontology rules, invariants, objectives, capabilities,
// decisions, verification tests, and ICG targets for rootFQN and its impacted dependents.
func (s *ImpactService) BusinessImpact(ctx context.Context, ws, rootFQN string, impacted []string) (*BusinessImpact, error) {
	if s.onto == nil || ws == "" {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(impacted)+1)
	fqns := make([]string, 0, len(impacted)+1)
	if rootFQN != "" {
		seen[rootFQN] = struct{}{}
		fqns = append(fqns, rootFQN)
	}
	for _, fqn := range impacted {
		if fqn == "" {
			continue
		}
		if _, dup := seen[fqn]; dup {
			continue
		}
		seen[fqn] = struct{}{}
		fqns = append(fqns, fqn)
	}
	if len(fqns) == 0 {
		return nil, nil
	}
	return s.onto.ResolveBusinessImpact(ctx, ws, fqns)
}

// CardOntology returns ontology lineage summary for entities touched by a card-context lookup.
func (s *ReportService) CardOntology(ctx context.Context, ws string, entities []domainmap.CodeEntity) *BusinessImpact {
	if s.onto == nil || ws == "" || len(entities) == 0 {
		return nil
	}
	res, err := s.onto.CardOntologySummary(ctx, ws, entities)
	if err != nil {
		return nil
	}
	return res
}
