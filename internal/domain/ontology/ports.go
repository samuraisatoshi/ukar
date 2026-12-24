package ontology

import "context"

// NodeFilter narrows NodeRepo.ListNodes queries inside a workspace.
type NodeFilter struct {
	Kind        NodeKind
	Status      LifecycleStatus
	Criticality Criticality
	Query       string
	Limit       int
}

// EdgeFilter narrows EdgeRepo.ListEdges queries inside a workspace.
type EdgeFilter struct {
	FromKind EndpointKind
	FromID   string
	ToKind   EndpointKind
	ToID     string
	Kind     RelationKind
	Status   LifecycleStatus
	Limit    int
}

// LineageDirection controls how Lineage traverses ontology edges.
type LineageDirection string

const (
	DirectionDownstream LineageDirection = "downstream"
	DirectionUpstream   LineageDirection = "upstream"
	DirectionBoth       LineageDirection = "both"
)

// LineageHop is one traversed edge along with its hop depth from the root.
type LineageHop struct {
	Depth     int          `json:"depth"`
	Direction string       `json:"direction"`
	Edge      OntologyEdge `json:"edge"`
}

// LineageResult contains the traversed lineage edges and hydrated ontology nodes.
type LineageResult struct {
	RootKind EndpointKind            `json:"root_kind"`
	RootID   string                  `json:"root_id"`
	Hops     []LineageHop            `json:"hops"`
	Nodes    map[string]OntologyNode `json:"nodes"`
}

// Summary aggregates counts of ontology nodes and edges inside a workspace.
type Summary struct {
	WorkspaceID string            `json:"workspace_id"`
	TotalNodes  int               `json:"total_nodes"`
	NodesByKind map[NodeKind]int  `json:"nodes_by_kind"`
	NodesByStat map[string]int    `json:"nodes_by_status"`
	TotalEdges  int               `json:"total_edges"`
	EdgesByKind map[string]int    `json:"edges_by_kind"`
	EdgesByStat map[string]int    `json:"edges_by_status"`
	Drifted     int               `json:"drifted_edges"`
}

// NodeRepo persists and queries workspace-scoped OntologyNode records.
type NodeRepo interface {
	UpsertNode(ctx context.Context, node OntologyNode) error
	GetNode(ctx context.Context, workspaceID, id string) (OntologyNode, error)
	ListNodes(ctx context.Context, workspaceID string, filter NodeFilter) ([]OntologyNode, error)
	DeleteNode(ctx context.Context, workspaceID, id string) error
}

// EdgeRepo persists and traverses workspace-scoped OntologyEdge records.
type EdgeRepo interface {
	UpsertEdge(ctx context.Context, edge OntologyEdge) error
	GetEdge(ctx context.Context, workspaceID, id string) (OntologyEdge, error)
	ListEdges(ctx context.Context, workspaceID string, filter EdgeFilter) ([]OntologyEdge, error)
	UpdateEdgeStatus(ctx context.Context, workspaceID, id string, status LifecycleStatus, targetHash string) error
	DeleteEdge(ctx context.Context, workspaceID, id string) error
	Lineage(ctx context.Context, workspaceID string, rootKind EndpointKind, rootID string, dir LineageDirection, maxDepth int) (LineageResult, error)
	Summary(ctx context.Context, workspaceID string) (Summary, error)
}
