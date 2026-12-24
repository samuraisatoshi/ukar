package rag

import (
	"maps"
	"slices"
	"sort"
	"strings"
)

// DefaultMaxSubgraphTokens is applied when PackToTokenBudget receives maxTokens <= 0.
const DefaultMaxSubgraphTokens = 2400

// ProvenanceTier ranks the trustworthiness of an evidence node.
type ProvenanceTier int

const (
	ProvenanceDrifted   ProvenanceTier = 0
	ProvenanceInferred  ProvenanceTier = 1
	ProvenanceExtracted ProvenanceTier = 2
	ProvenanceAuthored  ProvenanceTier = 3
	ProvenanceVerified  ProvenanceTier = 4
)

// EvidenceNode is a single deduplicated item in a GraphRAG evidence subgraph.
type EvidenceNode struct {
	ID           string            `json:"id"`
	Namespace    string            `json:"namespace"`
	Kind         string            `json:"kind,omitempty"`
	Title        string            `json:"title,omitempty"`
	Content      string            `json:"content"`
	Score        float64           `json:"score"`
	Hop          int               `json:"hop"`
	Provenance   ProvenanceTier    `json:"provenance"`
	AgeDays      float64           `json:"age_days,omitempty"`
	Drifted      bool              `json:"drifted,omitempty"`
	DriftWarning string            `json:"drift_warning,omitempty"`
	TokenCount   int               `json:"token_count"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// EvidenceEdge connects two nodes in an EvidenceSubgraph.
type EvidenceEdge struct {
	FromID   string `json:"from_id"`
	ToID     string `json:"to_id"`
	Relation string `json:"relation"`
	Status   string `json:"status,omitempty"`
	Drifted  bool   `json:"drifted,omitempty"`
}

// EvidenceSubgraph is the bounded, deduplicated output of GraphRAG expansion.
type EvidenceSubgraph struct {
	WorkspaceID   string         `json:"workspace_id"`
	Query         string         `json:"query"`
	Nodes         []EvidenceNode `json:"nodes"`
	Edges         []EvidenceEdge `json:"edges"`
	TotalTokens   int            `json:"total_tokens"`
	TrimmedCount  int            `json:"trimmed_count,omitempty"`
	DriftWarnings []string       `json:"drift_warnings,omitempty"`
	Warnings      []string       `json:"warnings,omitempty"`
}

// EstimateTokens approximates token count deterministically at ~4 bytes/token.
func EstimateTokens(text string) int {
	if len(text) == 0 {
		return 1
	}
	return max(1, (len(text)+3)/4)
}

type edgeKey struct {
	from, to, rel string
}

// SubgraphBuilder deduplicates nodes and edges before ranking and packing.
type SubgraphBuilder struct {
	nodes map[string]EvidenceNode
	edges map[edgeKey]EvidenceEdge
}

// NewSubgraphBuilder constructs an empty SubgraphBuilder.
func NewSubgraphBuilder() *SubgraphBuilder {
	return &SubgraphBuilder{
		nodes: make(map[string]EvidenceNode),
		edges: make(map[edgeKey]EvidenceEdge),
	}
}

// AddNode inserts or merges n by ID, keeping higher score, higher provenance,
// lower hop distance, and preserving any drift warning.
func (b *SubgraphBuilder) AddNode(n EvidenceNode) {
	if n.ID == "" {
		return
	}
	if n.TokenCount <= 0 {
		n.TokenCount = EstimateTokens(n.Content + " " + n.Title)
	}
	if n.Metadata != nil {
		cp := make(map[string]string, len(n.Metadata))
		maps.Copy(cp, n.Metadata)
		n.Metadata = cp
	}
	prev, exists := b.nodes[n.ID]
	if !exists {
		b.nodes[n.ID] = n
		return
	}
	if n.Score > prev.Score {
		prev.Score = n.Score
	}
	if n.Provenance > prev.Provenance {
		prev.Provenance = n.Provenance
	}
	if n.Hop < prev.Hop {
		prev.Hop = n.Hop
	}
	if prev.Title == "" && n.Title != "" {
		prev.Title = n.Title
	}
	if len(n.Content) > len(prev.Content) {
		prev.Content = n.Content
		prev.TokenCount = n.TokenCount
	}
	if n.Drifted {
		prev.Drifted = true
		if prev.DriftWarning == "" {
			prev.DriftWarning = n.DriftWarning
		}
	}
	if len(n.Metadata) > 0 {
		if prev.Metadata == nil {
			prev.Metadata = make(map[string]string, len(n.Metadata))
		}
		for k, v := range n.Metadata {
			if _, ok := prev.Metadata[k]; !ok {
				prev.Metadata[k] = v
			}
		}
	}
	b.nodes[n.ID] = prev
}

// AddEdge inserts or updates an edge keyed by (FromID, ToID, Relation).
func (b *SubgraphBuilder) AddEdge(e EvidenceEdge) {
	if e.FromID == "" || e.ToID == "" || e.Relation == "" {
		return
	}
	k := edgeKey{from: e.FromID, to: e.ToID, rel: e.Relation}
	if prev, ok := b.edges[k]; ok {
		if e.Drifted {
			prev.Drifted = true
		}
		if prev.Status == "" {
			prev.Status = e.Status
		}
		b.edges[k] = prev
		return
	}
	b.edges[k] = e
}

// Build materializes a deterministic EvidenceSubgraph from the accumulated graph.
func (b *SubgraphBuilder) Build(workspaceID, query string) EvidenceSubgraph {
	nodes := make([]EvidenceNode, 0, len(b.nodes))
	total := 0
	for _, n := range b.nodes {
		nodes = append(nodes, n)
		total += n.TokenCount
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Hop != nodes[j].Hop {
			return nodes[i].Hop < nodes[j].Hop
		}
		if nodes[i].Score != nodes[j].Score {
			return nodes[i].Score > nodes[j].Score
		}
		if nodes[i].Provenance != nodes[j].Provenance {
			return nodes[i].Provenance > nodes[j].Provenance
		}
		return nodes[i].ID < nodes[j].ID
	})

	edges := make([]EvidenceEdge, 0, len(b.edges))
	for _, e := range b.edges {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].FromID != edges[j].FromID {
			return edges[i].FromID < edges[j].FromID
		}
		if edges[i].ToID != edges[j].ToID {
			return edges[i].ToID < edges[j].ToID
		}
		return edges[i].Relation < edges[j].Relation
	})

	return EvidenceSubgraph{
		WorkspaceID:   workspaceID,
		Query:         query,
		Nodes:         nodes,
		Edges:         edges,
		TotalTokens:   total,
		DriftWarnings: collectDriftWarnings(nodes, edges),
	}
}

// PackToTokenBudget deterministically trims low-priority neighbors to fit maxTokens
// and drops any edge whose endpoint was trimmed so zero dangling edges remain.
func PackToTokenBudget(sg EvidenceSubgraph, maxTokens int) EvidenceSubgraph {
	if maxTokens <= 0 {
		maxTokens = DefaultMaxSubgraphTokens
	}
	candidates := append([]EvidenceNode(nil), sg.Nodes...)
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Hop != candidates[j].Hop {
			return candidates[i].Hop < candidates[j].Hop
		}
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		if candidates[i].Provenance != candidates[j].Provenance {
			return candidates[i].Provenance > candidates[j].Provenance
		}
		return candidates[i].ID < candidates[j].ID
	})

	packed := make([]EvidenceNode, 0, len(candidates))
	keptIDs := make(map[string]struct{}, len(candidates))
	used := 0
	for _, n := range candidates {
		tc := n.TokenCount
		if tc <= 0 {
			tc = EstimateTokens(n.Content + " " + n.Title)
			n.TokenCount = tc
		}
		if used+tc > maxTokens {
			continue
		}
		packed = append(packed, n)
		keptIDs[n.ID] = struct{}{}
		used += tc
	}

	if len(packed) == 0 && len(candidates) > 0 {
		top := candidates[0]
		limitBytes := maxTokens * 4
		if len(top.Content) > limitBytes {
			top.Content = strings.TrimSpace(top.Content[:limitBytes])
		}
		top.TokenCount = maxTokens
		packed = []EvidenceNode{top}
		keptIDs[top.ID] = struct{}{}
		used = maxTokens
	}

	edges := make([]EvidenceEdge, 0, len(sg.Edges))
	for _, e := range sg.Edges {
		if _, ok1 := keptIDs[e.FromID]; !ok1 {
			continue
		}
		if _, ok2 := keptIDs[e.ToID]; !ok2 {
			continue
		}
		edges = append(edges, e)
	}

	return EvidenceSubgraph{
		WorkspaceID:   sg.WorkspaceID,
		Query:         sg.Query,
		Nodes:         packed,
		Edges:         edges,
		TotalTokens:   used,
		TrimmedCount:  len(candidates) - len(packed),
		DriftWarnings: collectDriftWarnings(packed, edges),
		Warnings:      slices.Clone(sg.Warnings),
	}
}

func collectDriftWarnings(nodes []EvidenceNode, edges []EvidenceEdge) []string {
	seen := make(map[string]struct{})
	for _, n := range nodes {
		if n.Drifted {
			msg := n.DriftWarning
			if msg == "" {
				msg = "drifted evidence: " + n.ID
			}
			seen[msg] = struct{}{}
		}
	}
	for _, e := range edges {
		if e.Drifted {
			msg := "drifted edge: " + e.FromID + " -[" + e.Relation + "]-> " + e.ToID
			seen[msg] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for msg := range seen {
		out = append(out, msg)
	}
	slices.Sort(out)
	return out
}
