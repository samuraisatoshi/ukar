package ragapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type stubNeighborReader struct {
	nodes []domrag.EvidenceNode
	edges []domrag.EvidenceEdge
}

func (s stubNeighborReader) ExpandNeighbors(_ context.Context, _ string, _ []string, maxHops int) ([]domrag.EvidenceNode, []domrag.EvidenceEdge, error) {
	var out []domrag.EvidenceNode
	for _, n := range s.nodes {
		if n.Hop <= maxHops {
			out = append(out, n)
		}
	}
	return out, s.edges, nil
}

type stubNSSearcher struct {
	ns    string
	nodes []domrag.EvidenceNode
	err   error
}

func (s stubNSSearcher) Namespace() string { return s.ns }
func (s stubNSSearcher) Search(context.Context, KnowledgeSearchRequest) ([]domrag.EvidenceNode, error) {
	return s.nodes, s.err
}

type slowReranker struct {
	delay  time.Duration
	scores []float64
	err    error
}

func (r slowReranker) ScoreRelevance(ctx context.Context, _ string, _ []string) ([]float64, error) {
	if r.delay > 0 {
		select {
		case <-time.After(r.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.scores, r.err
}

func TestFederatedKnowledge_ParallelRRFErrorIsolationAndExpansion(t *testing.T) {
	exp := NewGraphExpansionService(stubNeighborReader{
		nodes: []domrag.EvidenceNode{
			{ID: "onto:BR-01", Namespace: "ontology", Hop: 1, Score: 0.7, Provenance: domrag.ProvenanceVerified, Content: "Rule BR-01"},
			{ID: "onto:OBJ-1", Namespace: "ontology", Hop: 2, Score: 0.6, Provenance: domrag.ProvenanceAuthored, Content: "Obj 1"},
			{ID: "onto:TOO-FAR", Namespace: "ontology", Hop: 5, Score: 0.9, Content: "Too far"},
		},
		edges: []domrag.EvidenceEdge{
			{FromID: "code:fn", ToID: "onto:BR-01", Relation: "enforced_by", Status: "verified"},
			{FromID: "onto:BR-01", ToID: "onto:OBJ-1", Relation: "supports", Status: "verified"},
		},
	})
	svc := NewFederatedKnowledgeService(
		exp,
		NewOptionalLLMReranker(slowReranker{delay: 500 * time.Millisecond}, 20*time.Millisecond),
		stubNSSearcher{ns: "code", nodes: []domrag.EvidenceNode{
			{ID: "code:fn", Content: "func Apply()", Provenance: domrag.ProvenanceVerified},
			{ID: "code:old", Content: "func Old()", Provenance: domrag.ProvenanceInferred, Drifted: true},
		}},
		stubNSSearcher{ns: "ontology", nodes: []domrag.EvidenceNode{
			{ID: "code:fn", Content: "func Apply() rule link", Provenance: domrag.ProvenanceVerified},
		}},
		stubNSSearcher{ns: "vault", err: errors.New("vault offline")},
	)

	sg, err := svc.Search(context.Background(), KnowledgeSearchRequest{
		WorkspaceID:  "ws-1",
		Query:        "Apply",
		MaxHops:      4, // clamped to 2
		K:            5,
		MaxTokens:    800,
		UseLLMRerank: true, // times out gracefully!
	})
	if err != nil {
		t.Fatalf("Search failed despite fallback: %v", err)
	}
	if sg.TotalTokens > 800 {
		t.Fatalf("exceeded token budget: %d", sg.TotalTokens)
	}
	if len(sg.Warnings) != 1 || !strings.Contains(sg.Warnings[0], "vault") {
		t.Fatalf("expected isolated vault warning, got %+v", sg.Warnings)
	}
	if sg.Nodes[0].ID != "code:fn" {
		t.Fatalf("expected verified fused code:fn first, got %+v", sg.Nodes)
	}
	if len(sg.DriftWarnings) == 0 {
		t.Fatal("expected drift warning for drifted node")
	}
	for _, n := range sg.Nodes {
		if n.ID == "onto:TOO-FAR" {
			t.Fatal("neighbor beyond maxHops=2 must not appear")
		}
	}
}

func BenchmarkFederatedKnowledge_PackAndRank(b *testing.B) {
	nodes := make([]domrag.EvidenceNode, 50)
	for i := range nodes {
		nodes[i] = domrag.EvidenceNode{
			ID:         string(rune('a' + i%26)) + strings.Repeat("x", i%5),
			Content:    strings.Repeat("rule business ledger ", 12),
			Score:      float64(50-i) / 50.0,
			Hop:        i % 3,
			Provenance: domrag.ProvenanceTier(i % 5),
		}
	}
	sg := domrag.EvidenceSubgraph{WorkspaceID: "ws", Query: "ledger", Nodes: nodes}
	for b.Loop() {
		ranked := domrag.RankByProvenance(sg.Nodes)
		_ = domrag.PackToTokenBudget(domrag.EvidenceSubgraph{Nodes: ranked}, 1200)
	}
}
