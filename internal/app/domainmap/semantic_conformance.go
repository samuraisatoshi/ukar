package dmapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// SemanticConformanceReader evaluates ontology coverage and drift rules for a workspace.
type SemanticConformanceReader interface {
	CheckSemanticConformance(ctx context.Context, workspaceID string) ([]domainmap.ConformanceResult, error)
}

// WithSemanticChecker attaches an optional SemanticConformanceReader so Check and Gate
// include ontology coverage and drift violations alongside structural rules.
func (s *ConformanceService) WithSemanticChecker(r SemanticConformanceReader) *ConformanceService {
	s.semantic = r
	return s
}
