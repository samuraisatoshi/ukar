package ragapp

import (
	"context"
	"errors"
	"strings"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ErrWorkspaceRequired is returned when a workspace-scoped GraphRAG operation omits workspaceID.
var ErrWorkspaceRequired = errors.New("ragapp: workspace_id is required")

// MaxAllowedGraphHops hard-caps GraphRAG expansion depth.
const MaxAllowedGraphHops = 2

// GraphNeighborReader fetches 1-2 hop ontology and call-graph neighbors for seed IDs.
type GraphNeighborReader interface {
	ExpandNeighbors(ctx context.Context, workspaceID string, seedIDs []string, maxHops int) ([]domrag.EvidenceNode, []domrag.EvidenceEdge, error)
}

// GraphExpandTraceSnap captures one transition step for Spock trace verification.
type GraphExpandTraceSnap struct {
	Action       string
	MaxHopSeen   int
	PackedCount  int
	PackedTokens int
	EdgeCount    int
}

// GraphExpansionService expands seed evidence across 1-2 ontology/call-graph hops,
// ranks by provenance and staleness, and packs deterministically to a token budget.
type GraphExpansionService struct {
	neighbors GraphNeighborReader
	onTrace   func(GraphExpandTraceSnap)
}

// NewGraphExpansionService creates a GraphExpansionService (neighbors may be nil).
func NewGraphExpansionService(neighbors GraphNeighborReader) *GraphExpansionService {
	return &GraphExpansionService{neighbors: neighbors}
}

// SetTraceHook attaches an optional callback emitting snapshots for Spock trace validation.
func (s *GraphExpansionService) SetTraceHook(fn func(GraphExpandTraceSnap)) {
	s.onTrace = fn
}

// Expand expands seeds by up to maxHops (clamped to [0, 2]), ranks by provenance,
// and packs into maxTokens with closed edges.
func (s *GraphExpansionService) Expand(
	ctx context.Context,
	workspaceID, query string,
	seeds []domrag.EvidenceNode,
	maxHops, maxTokens int,
) (domrag.EvidenceSubgraph, error) {
	if strings.TrimSpace(workspaceID) == "" && len(seeds) > 0 {
		// Global-only oracle queries may pass empty workspaceID when no graph reader runs.
		if s.neighbors != nil && maxHops != 0 {
			return domrag.EvidenceSubgraph{}, ErrWorkspaceRequired
		}
	}
	if maxHops < 0 {
		maxHops = MaxAllowedGraphHops
	}
	if maxHops > MaxAllowedGraphHops {
		maxHops = MaxAllowedGraphHops
	}

	builder := domrag.NewSubgraphBuilder()
	seedIDs := make([]string, 0, len(seeds))
	maxHopSeen := 0
	for _, seed := range seeds {
		seed.Hop = 0
		builder.AddNode(seed)
		if seed.ID != "" {
			seedIDs = append(seedIDs, seed.ID)
		}
	}
	s.emit("add_seed", maxHopSeen, len(seeds), 0, 0)

	if s.neighbors != nil && maxHops > 0 && len(seedIDs) > 0 && strings.TrimSpace(workspaceID) != "" {
		nbrNodes, nbrEdges, err := s.neighbors.ExpandNeighbors(ctx, workspaceID, seedIDs, maxHops)
		if err == nil {
			for _, n := range nbrNodes {
				if n.Hop < 1 {
					n.Hop = 1
				}
				if n.Hop > maxHops {
					n.Hop = maxHops
				}
				if n.Hop > maxHopSeen {
					maxHopSeen = n.Hop
				}
				builder.AddNode(n)
			}
			for _, e := range nbrEdges {
				builder.AddEdge(e)
			}
		}
		s.emit("expand_hop", maxHopSeen, len(nbrNodes), 0, len(nbrEdges))
	}

	built := builder.Build(workspaceID, query)
	built.Nodes = domrag.RankByProvenance(built.Nodes)
	packed := domrag.PackToTokenBudget(built, maxTokens)
	s.emit("pack_node", maxHopSeen, len(packed.Nodes), packed.TotalTokens, 0)
	s.emit("emit_edge", maxHopSeen, len(packed.Nodes), packed.TotalTokens, len(packed.Edges))
	s.emit("finish", maxHopSeen, len(packed.Nodes), packed.TotalTokens, len(packed.Edges))
	return packed, nil
}

func (s *GraphExpansionService) emit(action string, maxHop, packedCount, packedTokens, edgeCount int) {
	if s.onTrace == nil {
		return
	}
	s.onTrace(GraphExpandTraceSnap{
		Action:       action,
		MaxHopSeen:   maxHop,
		PackedCount:  packedCount,
		PackedTokens: packedTokens,
		EdgeCount:    edgeCount,
	})
}
