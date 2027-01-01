package ontology

import (
	"context"
	"fmt"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

// UpsertNodeInput carries fields to create or update an OntologyNode.
type UpsertNodeInput struct {
	ID          string
	WorkspaceID string
	Kind        domain.NodeKind
	Title       string
	Description string
	Status      domain.LifecycleStatus
	Criticality domain.Criticality
	Owner       string
	Metadata    map[string]string
}

// LinkEdgeInput carries fields to create or update an OntologyEdge.
type LinkEdgeInput struct {
	ID          string
	WorkspaceID string
	FromKind    domain.EndpointKind
	FromID      string
	ToKind      domain.EndpointKind
	ToID        string
	Kind        domain.RelationKind
	Status      domain.LifecycleStatus
	Provenance  domain.Provenance
	Confidence  float32
	EvidenceRef string
	TargetHash  string
	Metadata    map[string]string
}

// Service coordinates domain ontology validation, TBox checks, and lineage queries.
// Imports only Go standard library and internal/domain/ontology.
type Service struct {
	nodes      domain.NodeRepo
	edges      domain.EdgeRepo
	tbox       domain.TBox
	now        func() time.Time
	onMutation func(workspaceID, nodeID string)
}

// SetOnMutation registers a callback invoked after node or edge mutations.
func (s *Service) SetOnMutation(fn func(workspaceID, nodeID string)) {
	s.onMutation = fn
}

// NewService creates an ontology application Service.
func NewService(nodes domain.NodeRepo, edges domain.EdgeRepo, tbox domain.TBox) *Service {
	return &Service{
		nodes: nodes,
		edges: edges,
		tbox:  tbox,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// UpsertNode validates and persists an OntologyNode.
func (s *Service) UpsertNode(ctx context.Context, in UpsertNodeInput) (domain.OntologyNode, error) {
	node, err := domain.NewOntologyNode(
		in.ID, in.WorkspaceID, in.Kind, in.Title, in.Description,
		in.Status, in.Criticality, in.Owner, in.Metadata, s.now(),
	)
	if err != nil {
		return domain.OntologyNode{}, err
	}
	if err := s.nodes.UpsertNode(ctx, node); err != nil {
		return domain.OntologyNode{}, err
	}
	if s.onMutation != nil {
		s.onMutation(node.WorkspaceID, node.ID)
	}
	return node, nil
}

// GetNode fetches a single ontology node by (workspaceID, id).
func (s *Service) GetNode(ctx context.Context, workspaceID, id string) (domain.OntologyNode, error) {
	if workspaceID == "" {
		return domain.OntologyNode{}, domain.ErrEmptyWorkspace
	}
	if id == "" {
		return domain.OntologyNode{}, domain.ErrEmptyID
	}
	return s.nodes.GetNode(ctx, workspaceID, id)
}

// QueryNodes lists ontology nodes matching filter inside workspaceID.
func (s *Service) QueryNodes(ctx context.Context, workspaceID string, filter domain.NodeFilter) ([]domain.OntologyNode, error) {
	if workspaceID == "" {
		return nil, domain.ErrEmptyWorkspace
	}
	return s.nodes.ListNodes(ctx, workspaceID, filter)
}

// LinkEdge validates endpoint classes against domain-tbox.yaml and persists the edge.
func (s *Service) LinkEdge(ctx context.Context, in LinkEdgeInput) (domain.OntologyEdge, error) {
	conf := in.Confidence
	if conf == 0 {
		conf = 1.0
	}
	edge, err := domain.NewOntologyEdge(
		in.ID, in.WorkspaceID, in.FromKind, in.FromID, in.ToKind, in.ToID,
		in.Kind, in.Status, in.Provenance, conf, in.EvidenceRef, in.TargetHash,
		in.Metadata, s.now(),
	)
	if err != nil {
		return domain.OntologyEdge{}, err
	}

	fromClass, err := s.resolveClass(ctx, edge.WorkspaceID, edge.FromKind, edge.FromID)
	if err != nil {
		return domain.OntologyEdge{}, err
	}
	toClass, err := s.resolveClass(ctx, edge.WorkspaceID, edge.ToKind, edge.ToID)
	if err != nil {
		return domain.OntologyEdge{}, err
	}
	if err := s.tbox.ValidateEdge(fromClass, toClass, edge.Kind); err != nil {
		return domain.OntologyEdge{}, err
	}

	if err := s.edges.UpsertEdge(ctx, edge); err != nil {
		return domain.OntologyEdge{}, err
	}
	if s.onMutation != nil {
		if edge.FromKind != domain.EndpointCodeEntity && edge.FromKind != domain.EndpointICGEntity {
			s.onMutation(edge.WorkspaceID, edge.FromID)
		}
		if edge.ToKind != domain.EndpointCodeEntity && edge.ToKind != domain.EndpointICGEntity {
			s.onMutation(edge.WorkspaceID, edge.ToID)
		}
	}
	return edge, nil
}

// UpdateEdgeStatus transitions an edge status (for example implemented -> verified or drifted).
func (s *Service) UpdateEdgeStatus(ctx context.Context, workspaceID, id string, status domain.LifecycleStatus, targetHash string) error {
	if workspaceID == "" {
		return domain.ErrEmptyWorkspace
	}
	if id == "" {
		return domain.ErrEmptyID
	}
	if !status.Valid() {
		return domain.ErrInvalidStatus
	}
	return s.edges.UpdateEdgeStatus(ctx, workspaceID, id, status, targetHash)
}

// GetEdge fetches a single ontology edge by (workspaceID, id).
func (s *Service) GetEdge(ctx context.Context, workspaceID, id string) (domain.OntologyEdge, error) {
	if workspaceID == "" {
		return domain.OntologyEdge{}, domain.ErrEmptyWorkspace
	}
	if id == "" {
		return domain.OntologyEdge{}, domain.ErrEmptyID
	}
	return s.edges.GetEdge(ctx, workspaceID, id)
}

// ListEdges returns edges matching filter inside workspaceID.
func (s *Service) ListEdges(ctx context.Context, workspaceID string, filter domain.EdgeFilter) ([]domain.OntologyEdge, error) {
	if workspaceID == "" {
		return nil, domain.ErrEmptyWorkspace
	}
	return s.edges.ListEdges(ctx, workspaceID, filter)
}

// UnlinkEdge deletes an ontology edge by (workspaceID, id) and notifies mutation listeners.
func (s *Service) UnlinkEdge(ctx context.Context, workspaceID, id string) error {
	if workspaceID == "" {
		return domain.ErrEmptyWorkspace
	}
	if id == "" {
		return domain.ErrEmptyID
	}
	existing, err := s.edges.GetEdge(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if err := s.edges.DeleteEdge(ctx, workspaceID, id); err != nil {
		return err
	}
	if s.onMutation != nil {
		if existing.FromKind != domain.EndpointCodeEntity && existing.FromKind != domain.EndpointICGEntity {
			s.onMutation(existing.WorkspaceID, existing.FromID)
		}
		if existing.ToKind != domain.EndpointCodeEntity && existing.ToKind != domain.EndpointICGEntity {
			s.onMutation(existing.WorkspaceID, existing.ToID)
		}
	}
	return nil
}

// Lineage walks upstream/downstream ontology links from rootKind/rootID.
func (s *Service) Lineage(
	ctx context.Context,
	workspaceID string,
	rootKind domain.EndpointKind,
	rootID string,
	dir domain.LineageDirection,
	maxDepth int,
) (domain.LineageResult, error) {
	if workspaceID == "" {
		return domain.LineageResult{}, domain.ErrEmptyWorkspace
	}
	if !rootKind.Valid() {
		return domain.LineageResult{}, domain.ErrInvalidEndpointKind
	}
	if rootID == "" {
		return domain.LineageResult{}, domain.ErrEmptyID
	}
	return s.edges.Lineage(ctx, workspaceID, rootKind, rootID, dir, maxDepth)
}

// Summary returns aggregate ontology node/edge counts for workspaceID.
func (s *Service) Summary(ctx context.Context, workspaceID string) (domain.Summary, error) {
	if workspaceID == "" {
		return domain.Summary{}, domain.ErrEmptyWorkspace
	}
	return s.edges.Summary(ctx, workspaceID)
}

func (s *Service) resolveClass(ctx context.Context, workspaceID string, kind domain.EndpointKind, id string) (string, error) {
	if kind != domain.EndpointOntology {
		return string(kind), nil
	}
	n, err := s.nodes.GetNode(ctx, workspaceID, id)
	if err != nil {
		return "", fmt.Errorf("ontology: resolve endpoint %q: %w", id, err)
	}
	return string(n.Kind), nil
}
