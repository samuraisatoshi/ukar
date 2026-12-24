package ontology

import (
	"context"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

// ReconcileCodeHashes detects implemented or verified enforced_by/verified_by
// edges whose code target hash changed, transitions them to drifted while
// preserving OldHash, and returns the sorted findings.
func (s *Service) ReconcileCodeHashes(ctx context.Context, workspaceID string, currentHashes map[string]string) ([]domain.DriftFinding, error) {
	if workspaceID == "" {
		return nil, domain.ErrEmptyWorkspace
	}
	if len(currentHashes) == 0 {
		return nil, nil
	}
	edges, err := s.edges.ListEdges(ctx, workspaceID, domain.EdgeFilter{Limit: 10000})
	if err != nil {
		return nil, err
	}
	findings := domain.DetectHashDrift(edges, currentHashes, s.now())
	for _, f := range findings {
		if uerr := s.UpdateEdgeStatus(ctx, workspaceID, f.EdgeID, domain.StatusDrifted, f.OldHash); uerr != nil {
			return findings, uerr
		}
		if s.onMutation != nil && f.FromID != "" {
			s.onMutation(workspaceID, f.FromID)
		}
	}
	return findings, nil
}

// ListDrifted returns all ontology edges currently in drifted status for workspaceID.
func (s *Service) ListDrifted(ctx context.Context, workspaceID string) ([]domain.OntologyEdge, error) {
	if workspaceID == "" {
		return nil, domain.ErrEmptyWorkspace
	}
	return s.edges.ListEdges(ctx, workspaceID, domain.EdgeFilter{
		Status: domain.StatusDrifted,
		Limit:  5000,
	})
}
