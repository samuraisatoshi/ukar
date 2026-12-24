package dmapp

import (
	"context"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ImpactService answers "what does changing X affect?" questions by traversing
// the relation graph downstream from one or more starting FQNs.
//
// Dependency Inversion: ImpactService depends only on the domainmap.RelationGraph
// port; it never references a concrete infra adapter.
type ImpactService struct {
	graph domainmap.RelationGraph
	onto  OntologyImpactReader
}

// NewImpactService returns an ImpactService backed by graph.
func NewImpactService(graph domainmap.RelationGraph) *ImpactService {
	return &ImpactService{graph: graph}
}

// WithOntologyReader wires an optional ontology reader for BusinessImpact enrichment.
func (s *ImpactService) WithOntologyReader(onto OntologyImpactReader) *ImpactService {
	s.onto = onto
	return s
}

// Impact returns the sorted, deduplicated set of FQNs that are downstream of
// fqn within ws, traversing at most maxDepth hops via the given relation kinds.
//
// A nil or empty kinds slice means all relation kinds are followed.
// Returns an empty (non-nil) slice when fqn has no outgoing edges or maxDepth ≤ 0.
func (s *ImpactService) Impact(
	ctx context.Context,
	ws, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]string, error) {
	fqnSet, err := s.impactedFQNSet(ctx, ws, fqn, kinds, maxDepth)
	if err != nil {
		return nil, fmt.Errorf("impact_service: impact %q: %w", fqn, err)
	}
	return sortedKeys(fqnSet), nil
}

// CrossImpact returns the sorted, deduplicated intersection of the FQN sets
// impacted by fqnA and fqnB independently (same ws, kinds, and maxDepth for
// both traversals).
//
// Returns an empty (non-nil) slice when the two impact sets share no FQNs.
func (s *ImpactService) CrossImpact(
	ctx context.Context,
	ws, fqnA, fqnB string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]string, error) {
	if maxDepth <= 0 {
		maxDepth = 10
	}
	setA, err := s.impactedFQNSet(ctx, ws, fqnA, kinds, maxDepth)
	if err != nil {
		return nil, fmt.Errorf("impact_service: cross-impact A=%q: %w", fqnA, err)
	}
	setB, err := s.impactedFQNSet(ctx, ws, fqnB, kinds, maxDepth)
	if err != nil {
		return nil, fmt.Errorf("impact_service: cross-impact B=%q: %w", fqnB, err)
	}

	intersection := make(map[string]struct{})
	for f := range setA {
		if _, ok := setB[f]; ok {
			intersection[f] = struct{}{}
		}
	}
	return sortedKeys(intersection), nil
}

// Dependents returns the sorted, deduplicated set of FQNs that depend on /
// consume fqn within ws — the reverse-direction counterpart of Impact,
// traversing at most maxDepth hops via the given relation kinds upstream
// (backward) instead of downstream (forward).
//
// A nil or empty kinds slice means all relation kinds are followed.
// Returns an empty (non-nil) slice when fqn has no incoming edges or
// maxDepth ≤ 0.
func (s *ImpactService) Dependents(
	ctx context.Context,
	ws, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) ([]string, error) {
	fqnSet, err := s.dependentFQNSet(ctx, ws, fqn, kinds, maxDepth)
	if err != nil {
		return nil, fmt.Errorf("impact_service: dependents %q: %w", fqn, err)
	}
	return sortedKeys(fqnSet), nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// impactedFQNSet calls RelationGraph.Descendants and collects the unique set
// of To-FQNs from the returned edges. This is the shared building block used
// by both Impact and CrossImpact.
func (s *ImpactService) impactedFQNSet(
	ctx context.Context,
	ws, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) (map[string]struct{}, error) {
	relations, err := s.graph.Descendants(ctx, ws, fqn, kinds, maxDepth)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(relations))
	for _, rel := range relations {
		seen[rel.To] = struct{}{}
	}
	return seen, nil
}

// dependentFQNSet calls RelationGraph.Ancestors and collects the unique set
// of From-FQNs from the returned edges — the reverse-direction counterpart
// of impactedFQNSet, used by Dependents.
func (s *ImpactService) dependentFQNSet(
	ctx context.Context,
	ws, fqn string,
	kinds []domainmap.RelationKind,
	maxDepth int,
) (map[string]struct{}, error) {
	relations, err := s.graph.Ancestors(ctx, ws, fqn, kinds, maxDepth)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(relations))
	for _, rel := range relations {
		seen[rel.From] = struct{}{}
	}
	return seen, nil
}

// sortedKeys returns the keys of m in sorted order as a slice.
// Returns a non-nil empty slice when m is empty.
func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
