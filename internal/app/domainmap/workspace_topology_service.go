package dmapp

import (
	"context"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceNode is one workspace in the topology view — the group-level
// counterpart of GraphNode (which is one package within a single workspace).
type WorkspaceNode struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // standalone | orchestrator | component
	ParentID string `json:"parent_id,omitempty"`
}

// Workspace-topology edge kinds. Kept as string constants (not a closed enum
// type) because they flow straight into GraphEdge-shaped JSON for the
// template, same convention as domainmap.RelationKind.
const (
	WorkspaceEdgeStructural     = "structural"
	WorkspaceEdgeContract       = "contract"
	WorkspaceEdgeDeployConsumer = "deploy-consumer"
)

// WorkspaceEdge is one relationship between two workspaces in the group.
type WorkspaceEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Label  string `json:"label,omitempty"`
}

// WorkspaceTopology is the group-level graph handed to the template's group
// view — nodes are workspaces, not packages.
type WorkspaceTopology struct {
	Workspaces []WorkspaceNode `json:"workspaces"`
	Edges      []WorkspaceEdge `json:"edges"`
}

// WorkspaceTopologyService builds the orchestrator+components topology for
// domainmap.view-export's group view. Contracts are a single global
// repository (not workspace-partitioned — CD-CONTRACT-A3), so contracts/
// dependents are plain shared dependencies; deploy manifests ARE scoped per
// governance group (component workspaces resolve to their orchestrator), so
// manifestsFor is a factory, mirroring the ManifestFactory convention
// already used at the composition root (register_infra.go).
type WorkspaceTopologyService struct {
	wsRepo       workspace.WorkspaceRepository
	contracts    contract.ContractRepository
	dependents   contract.ContractDependentRepository
	manifestsFor func(scope string) deploy.ManifestRepo
}

// NewWorkspaceTopologyService returns a WorkspaceTopologyService. contracts/
// dependents/manifestsFor may be nil to disable that edge kind (e.g. in
// tests exercising only structural edges) — BuildTopology skips a nil
// dependency instead of erroring.
func NewWorkspaceTopologyService(
	wsRepo workspace.WorkspaceRepository,
	contracts contract.ContractRepository,
	dependents contract.ContractDependentRepository,
	manifestsFor func(scope string) deploy.ManifestRepo,
) *WorkspaceTopologyService {
	return &WorkspaceTopologyService{
		wsRepo: wsRepo, contracts: contracts, dependents: dependents, manifestsFor: manifestsFor,
	}
}

// BuildTopology resolves the full group (orchestrator + every component) that
// anyMemberWorkspaceID belongs to — including a standalone workspace, whose
// "group" is just itself — and returns its structural, contract, and
// deploy-consumer edges. Contract/deploy-consumer edges are included only
// between two members of the SAME group; a dependent or consumer outside the
// group is not shown (out of scope for this view — see card scope doc).
func (s *WorkspaceTopologyService) BuildTopology(ctx context.Context, anyMemberWorkspaceID string) (WorkspaceTopology, error) {
	members, err := s.wsRepo.FindGroupMembers(ctx, anyMemberWorkspaceID)
	if err != nil {
		return WorkspaceTopology{}, err
	}
	if len(members) == 0 {
		ws, err := s.wsRepo.FindByID(ctx, anyMemberWorkspaceID)
		if err != nil {
			return WorkspaceTopology{}, err
		}
		if ws == nil {
			return WorkspaceTopology{}, workspace.ErrNotFound
		}
		members = []*workspace.Workspace{ws}
	}

	memberIDs := make(map[string]bool, len(members))
	nodes := make([]WorkspaceNode, 0, len(members))
	scope := anyMemberWorkspaceID
	for _, w := range members {
		id := w.ID.String()
		memberIDs[id] = true
		nodes = append(nodes, WorkspaceNode{
			ID: id, Name: w.Name, Type: string(w.WorkspaceType), ParentID: w.ParentWorkspaceID,
		})
		if w.WorkspaceType == workspace.TypeOrchestrator {
			scope = id // governance scope key — same resolution ManifestFactory uses
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })

	var edges []WorkspaceEdge
	for _, w := range members {
		if w.ParentWorkspaceID != "" && memberIDs[w.ParentWorkspaceID] {
			edges = append(edges, WorkspaceEdge{
				Source: w.ParentWorkspaceID, Target: w.ID.String(), Kind: WorkspaceEdgeStructural,
			})
		}
	}

	if s.contracts != nil && s.dependents != nil {
		contractEdges, err := s.contractEdges(ctx, memberIDs)
		if err != nil {
			return WorkspaceTopology{}, err
		}
		edges = append(edges, contractEdges...)
	}
	if s.manifestsFor != nil {
		deployEdges, err := s.deployConsumerEdges(ctx, scope, memberIDs)
		if err != nil {
			return WorkspaceTopology{}, err
		}
		edges = append(edges, deployEdges...)
	}

	edges = dedupeWorkspaceEdges(edges)
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Source != edges[j].Source {
			return edges[i].Source < edges[j].Source
		}
		if edges[i].Target != edges[j].Target {
			return edges[i].Target < edges[j].Target
		}
		return edges[i].Kind < edges[j].Kind
	})

	return WorkspaceTopology{Workspaces: nodes, Edges: edges}, nil
}

// contractEdges returns one edge per (owner, dependent) pair within
// memberIDs — the real, validated provider/consumer relationship (a
// dependent must have explicitly registered via contract.register /
// contract-dependent, unlike deploy manifest Consumers which is free text).
func (s *WorkspaceTopologyService) contractEdges(ctx context.Context, memberIDs map[string]bool) ([]WorkspaceEdge, error) {
	var edges []WorkspaceEdge
	for ownerID := range memberIDs {
		owned, err := s.contracts.ListByOwner(ctx, ownerID)
		if err != nil {
			return nil, err
		}
		for _, c := range owned {
			deps, err := s.dependents.ListByContract(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			for _, d := range deps {
				if d.DependentWorkspaceID == c.OwnerWorkspaceID || !memberIDs[d.DependentWorkspaceID] {
					continue
				}
				edges = append(edges, WorkspaceEdge{
					Source: c.OwnerWorkspaceID, Target: d.DependentWorkspaceID,
					Kind: WorkspaceEdgeContract, Label: c.ID,
				})
			}
		}
	}
	return edges, nil
}

// deployConsumerEdges returns one edge per (owner, consumer) pair within
// memberIDs, derived from Manifest.Consumers — free-text, never validated
// against real workspace IDs at write time (manifest_ownership.go), so this
// is a heuristic signal, weaker than contractEdges. An empty env fetches
// every environment in one call (ManifestRepo.ListManifests contract).
func (s *WorkspaceTopologyService) deployConsumerEdges(ctx context.Context, scope string, memberIDs map[string]bool) ([]WorkspaceEdge, error) {
	manifests, err := s.manifestsFor(scope).ListManifests(ctx, "")
	if err != nil {
		return nil, err
	}
	var edges []WorkspaceEdge
	for _, m := range manifests {
		if !memberIDs[m.OwnerWorkspaceID] {
			continue
		}
		for _, consumer := range m.Consumers {
			if consumer == m.OwnerWorkspaceID || !memberIDs[consumer] {
				continue
			}
			edges = append(edges, WorkspaceEdge{
				Source: m.OwnerWorkspaceID, Target: consumer,
				Kind: WorkspaceEdgeDeployConsumer, Label: m.Service,
			})
		}
	}
	return edges, nil
}

func dedupeWorkspaceEdges(edges []WorkspaceEdge) []WorkspaceEdge {
	seen := make(map[string]bool, len(edges))
	out := make([]WorkspaceEdge, 0, len(edges))
	for _, e := range edges {
		key := e.Source + "|" + e.Target + "|" + e.Kind + "|" + e.Label
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, e)
	}
	return out
}
