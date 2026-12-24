package rag

import (
	"strings"
	"testing"
)

func TestSubgraphBuilder_DeduplicatesAndMerges(t *testing.T) {
	b := NewSubgraphBuilder()
	b.AddNode(EvidenceNode{ID: "n1", Namespace: "code", Content: "short", Score: 0.4, Hop: 2, Provenance: ProvenanceInferred})
	b.AddNode(EvidenceNode{ID: "n1", Namespace: "code", Content: "much longer content body", Score: 0.9, Hop: 1, Provenance: ProvenanceVerified, Drifted: true})
	b.AddEdge(EvidenceEdge{FromID: "n1", ToID: "n2", Relation: "enforced_by", Status: "verified"})
	b.AddEdge(EvidenceEdge{FromID: "n1", ToID: "n2", Relation: "enforced_by", Drifted: true})

	sg := b.Build("ws-1", "test")
	if len(sg.Nodes) != 1 {
		t.Fatalf("want 1 deduplicated node, got %d", len(sg.Nodes))
	}
	if sg.Nodes[0].Hop != 1 || sg.Nodes[0].Score != 0.9 || sg.Nodes[0].Provenance != ProvenanceVerified || !sg.Nodes[0].Drifted {
		t.Fatalf("merge did not preserve best attributes: %+v", sg.Nodes[0])
	}
	if len(sg.Edges) != 1 || !sg.Edges[0].Drifted {
		t.Fatalf("edge dedup failed: %+v", sg.Edges)
	}
	if len(sg.DriftWarnings) != 2 {
		t.Fatalf("expected node + edge drift warnings, got %+v", sg.DriftWarnings)
	}
}

func TestPackToTokenBudget_TrimsAndClosesEdges(t *testing.T) {
	sg := EvidenceSubgraph{
		WorkspaceID: "ws-1",
		Query:       "q",
		Nodes: []EvidenceNode{
			{ID: "seed", Hop: 0, Score: 0.9, TokenCount: 20, Content: strings.Repeat("a", 80)},
			{ID: "near", Hop: 1, Score: 0.8, TokenCount: 20, Content: strings.Repeat("b", 80)},
			{ID: "far", Hop: 2, Score: 0.7, TokenCount: 25, Content: strings.Repeat("c", 100)},
		},
		Edges: []EvidenceEdge{
			{FromID: "seed", ToID: "near", Relation: "calls"},
			{FromID: "near", ToID: "far", Relation: "calls"},
		},
	}

	packed := PackToTokenBudget(sg, 45)
	if packed.TotalTokens > 45 {
		t.Fatalf("total tokens %d exceeded budget 45", packed.TotalTokens)
	}
	if len(packed.Nodes) != 2 || packed.TrimmedCount != 1 {
		t.Fatalf("unexpected packed nodes/trimmed: nodes=%d trimmed=%d", len(packed.Nodes), packed.TrimmedCount)
	}
	if len(packed.Edges) != 1 || packed.Edges[0].ToID != "near" {
		t.Fatalf("expected dangling edge to far dropped, got %+v", packed.Edges)
	}

	// Budget smaller than a single node truncates top node to maxTokens.
	tiny := PackToTokenBudget(sg, 5)
	if len(tiny.Nodes) != 1 || tiny.TotalTokens != 5 || len(tiny.Edges) != 0 {
		t.Fatalf("unexpected tiny pack: %+v", tiny)
	}
}
