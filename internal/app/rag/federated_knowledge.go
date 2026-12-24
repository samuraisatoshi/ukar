package ragapp

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

const (
	federatedRRFK = 60.0
	defaultFedK   = 10
)

// KnowledgeSearchRequest configures a federated multi-namespace GraphRAG query.
type KnowledgeSearchRequest struct {
	WorkspaceID  string             `json:"workspace_id"`
	Query        string             `json:"query"`
	Scope        string             `json:"scope,omitempty"` // "workspace" | "global" | "all"
	Namespaces   []string           `json:"namespaces,omitempty"`
	Kind         string             `json:"kind,omitempty"`
	Capability   string             `json:"capability,omitempty"`
	MaxHops      int                `json:"max_hops,omitempty"`
	K            int                `json:"k,omitempty"`
	MaxTokens    int                `json:"max_tokens,omitempty"`
	Weights      map[string]float64 `json:"weights,omitempty"`
	UseLLMRerank bool               `json:"use_llm_rerank,omitempty"`
}

// NamespaceSearcher searches a single knowledge namespace (code, ontology, vault, kb, contracts, oracle).
type NamespaceSearcher interface {
	Namespace() string
	Search(ctx context.Context, req KnowledgeSearchRequest) ([]domrag.EvidenceNode, error)
}

// FederatedKnowledgeService queries registered namespaces concurrently, fuses
// results with weighted RRF, applies provenance reranking and optional LLM
// reranking, expands 1-2 hops via GraphExpansionService, and packs to token budget.
type FederatedKnowledgeService struct {
	searchers map[string]NamespaceSearcher
	expander  *GraphExpansionService
	reranker  *OptionalLLMReranker
}

// NewFederatedKnowledgeService constructs a federated search service.
func NewFederatedKnowledgeService(expander *GraphExpansionService, reranker *OptionalLLMReranker, searchers ...NamespaceSearcher) *FederatedKnowledgeService {
	m := make(map[string]NamespaceSearcher, len(searchers))
	for _, s := range searchers {
		if s != nil && s.Namespace() != "" {
			m[s.Namespace()] = s
		}
	}
	return &FederatedKnowledgeService{
		searchers: m,
		expander:  expander,
		reranker:  reranker,
	}
}

// Search executes a federated GraphRAG query with per-namespace error isolation.
func (s *FederatedKnowledgeService) Search(ctx context.Context, req KnowledgeSearchRequest) (domrag.EvidenceSubgraph, error) {
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		return domrag.EvidenceSubgraph{}, domrag.ErrEmptyText
	}
	req.WorkspaceID = strings.TrimSpace(req.WorkspaceID)
	req.Scope = strings.ToLower(strings.TrimSpace(req.Scope))
	if req.Scope == "" {
		req.Scope = "all"
	}
	if req.K <= 0 {
		req.K = defaultFedK
	}
	if req.MaxTokens <= 0 {
		req.MaxTokens = domrag.DefaultMaxSubgraphTokens
	}

	selected := s.selectSearchers(req)
	globalOnly := req.Scope == "global" && len(selected) == 1 && selected[0].Namespace() == "oracle"
	if req.WorkspaceID == "" && !globalOnly {
		return domrag.EvidenceSubgraph{}, ErrWorkspaceRequired
	}

	type nsResult struct {
		ns    string
		nodes []domrag.EvidenceNode
		err   error
	}
	results := make([]nsResult, len(selected))
	var wg sync.WaitGroup
	for i, sr := range selected {
		wg.Add(1)
		go func(idx int, searcher NamespaceSearcher) {
			defer wg.Done()
			nodes, err := searcher.Search(ctx, req)
			results[idx] = nsResult{ns: searcher.Namespace(), nodes: nodes, err: err}
		}(i, sr)
	}
	wg.Wait()

	fused := make(map[string]domrag.EvidenceNode)
	var warnings []string
	for _, res := range results {
		if res.err != nil {
			warnings = append(warnings, fmt.Sprintf("namespace %s error: %v", res.ns, res.err))
			continue
		}
		weight := 1.0
		if w, ok := req.Weights[res.ns]; ok && w > 0 {
			weight = w
		}
		for rank, n := range res.nodes {
			if n.ID == "" {
				continue
			}
			if n.Namespace == "" {
				n.Namespace = res.ns
			}
			rrf := weight / (federatedRRFK + float64(rank+1))
			if prev, exists := fused[n.ID]; exists {
				prev.Score += rrf
				if n.Provenance > prev.Provenance {
					prev.Provenance = n.Provenance
				}
				if n.Drifted {
					prev.Drifted = true
				}
				fused[n.ID] = prev
			} else {
				n.Score = rrf
				n.Hop = 0
				fused[n.ID] = n
			}
		}
	}

	seeds := make([]domrag.EvidenceNode, 0, len(fused))
	for _, n := range fused {
		seeds = append(seeds, n)
	}
	seeds = domrag.RankByProvenance(seeds)
	if req.UseLLMRerank && s.reranker != nil {
		seeds = s.reranker.Rerank(ctx, req.Query, seeds)
	}
	if len(seeds) > req.K {
		seeds = seeds[:req.K]
	}

	var sg domrag.EvidenceSubgraph
	var err error
	if s.expander != nil {
		sg, err = s.expander.Expand(ctx, req.WorkspaceID, req.Query, seeds, req.MaxHops, req.MaxTokens)
		if err != nil {
			return domrag.EvidenceSubgraph{}, err
		}
	} else {
		b := domrag.NewSubgraphBuilder()
		for _, seed := range seeds {
			b.AddNode(seed)
		}
		sg = domrag.PackToTokenBudget(b.Build(req.WorkspaceID, req.Query), req.MaxTokens)
	}
	if len(warnings) > 0 {
		slices.Sort(warnings)
		sg.Warnings = append(sg.Warnings, warnings...)
	}
	return sg, nil
}

func (s *FederatedKnowledgeService) selectSearchers(req KnowledgeSearchRequest) []NamespaceSearcher {
	if len(req.Namespaces) > 0 {
		out := make([]NamespaceSearcher, 0, len(req.Namespaces))
		seen := make(map[string]struct{}, len(req.Namespaces))
		for _, ns := range req.Namespaces {
			ns = strings.ToLower(strings.TrimSpace(ns))
			if _, dup := seen[ns]; dup {
				continue
			}
			if sr, ok := s.searchers[ns]; ok {
				seen[ns] = struct{}{}
				out = append(out, sr)
			}
		}
		return out
	}
	names := make([]string, 0, len(s.searchers))
	for ns := range s.searchers {
		if req.Scope == "workspace" && ns == "oracle" {
			continue
		}
		if req.Scope == "global" && ns != "oracle" {
			continue
		}
		names = append(names, ns)
	}
	sort.Strings(names)
	out := make([]NamespaceSearcher, 0, len(names))
	for _, ns := range names {
		out = append(out, s.searchers[ns])
	}
	return out
}
