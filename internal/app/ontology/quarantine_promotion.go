package ontology

import (
	"context"
	"maps"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

// QuarantinePromotionService manages proposed ontology nodes awaiting human
// or governance promotion, merge, or rejection with full audit metadata.
type QuarantinePromotionService struct {
	svc          *Service
	edgeVerifier *EdgeVerificationService
}

// NewQuarantinePromotionService constructs a QuarantinePromotionService.
func NewQuarantinePromotionService(svc *Service) *QuarantinePromotionService {
	return &QuarantinePromotionService{svc: svc}
}

// WithEdgeVerifier attaches deterministic outgoing-edge verification on Promote.
func (s *QuarantinePromotionService) WithEdgeVerifier(v *EdgeVerificationService) *QuarantinePromotionService {
	s.edgeVerifier = v
	return s
}

// ListProposed returns all nodes currently marked metadata.quarantine="proposed".
func (s *QuarantinePromotionService) ListProposed(ctx context.Context, workspaceID string) ([]domain.OntologyNode, error) {
	nodes, err := s.svc.QueryNodes(ctx, workspaceID, domain.NodeFilter{Limit: 5000})
	if err != nil {
		return nil, err
	}
	var out []domain.OntologyNode
	for _, n := range nodes {
		if n.Metadata["quarantine"] == "proposed" {
			out = append(out, n)
		}
	}
	return out, nil
}

// Promote clears quarantine on nodeID, records audit metadata, and transitions
// status to implemented (or deprecated with merged_into when targetMergeID is set).
func (s *QuarantinePromotionService) Promote(ctx context.Context, workspaceID, nodeID, actor, targetMergeID string) (domain.OntologyNode, error) {
	node, err := s.svc.GetNode(ctx, workspaceID, nodeID)
	if err != nil {
		return domain.OntologyNode{}, err
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	meta := make(map[string]string, len(node.Metadata)+4)
	maps.Copy(meta, node.Metadata)
	meta["promoted_by"] = actor
	meta["promoted_at"] = s.svc.now().Format(time.RFC3339)

	status := domain.StatusImplemented
	merged := strings.TrimSpace(targetMergeID) != ""
	if merged {
		meta["quarantine"] = "merged"
		meta["merged_into"] = targetMergeID
		status = domain.StatusDeprecated
	} else {
		meta["quarantine"] = "promoted"
	}
	updated, err := s.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          node.ID,
		WorkspaceID: workspaceID,
		Kind:        node.Kind,
		Title:       node.Title,
		Description: node.Description,
		Status:      status,
		Criticality: node.Criticality,
		Owner:       actor,
		Metadata:    meta,
	})
	if err != nil {
		return domain.OntologyNode{}, err
	}
	if merged {
		if err := s.deprecateOutgoingEdges(ctx, workspaceID, node.ID); err != nil {
			return updated, err
		}
	} else if s.edgeVerifier != nil {
		if _, err := s.edgeVerifier.Verify(ctx, VerifyEdgesInput{
			WorkspaceID:        workspaceID,
			NodeID:             node.ID,
			IncludeImplemented: false,
		}); err != nil {
			return updated, err
		}
	}
	return updated, nil
}

// Reject marks a quarantined node as deprecated and records rejection audit fields.
func (s *QuarantinePromotionService) Reject(ctx context.Context, workspaceID, nodeID, actor, reason string) (domain.OntologyNode, error) {
	node, err := s.svc.GetNode(ctx, workspaceID, nodeID)
	if err != nil {
		return domain.OntologyNode{}, err
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	meta := make(map[string]string, len(node.Metadata)+4)
	maps.Copy(meta, node.Metadata)
	meta["quarantine"] = "rejected"
	meta["rejected_by"] = actor
	meta["rejected_reason"] = reason
	meta["rejected_at"] = s.svc.now().Format(time.RFC3339)

	updated, err := s.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          node.ID,
		WorkspaceID: workspaceID,
		Kind:        node.Kind,
		Title:       node.Title,
		Description: node.Description,
		Status:      domain.StatusDeprecated,
		Criticality: node.Criticality,
		Owner:       node.Owner,
		Metadata:    meta,
	})
	if err != nil {
		return domain.OntologyNode{}, err
	}
	if err := s.deprecateOutgoingEdges(ctx, workspaceID, node.ID); err != nil {
		return updated, err
	}
	return updated, nil
}

func (s *QuarantinePromotionService) deprecateOutgoingEdges(ctx context.Context, workspaceID, nodeID string) error {
	edges, err := s.svc.ListEdges(ctx, workspaceID, domain.EdgeFilter{
		FromKind: domain.EndpointOntology,
		FromID:   nodeID,
		Limit:    10000,
	})
	if err != nil {
		return err
	}
	for _, e := range edges {
		if e.Status == domain.StatusDeprecated {
			continue
		}
		if err := s.svc.UpdateEdgeStatus(ctx, workspaceID, e.ID, domain.StatusDeprecated, e.TargetHash); err != nil {
			return err
		}
	}
	return nil
}
