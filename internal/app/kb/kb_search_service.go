package kbapp

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
)

const (
	defaultSearchDepth = 2
	defaultSearchLimit = 5
	kindRefines        = "REFINES"
	kindContradicts    = "CONTRADICTS"
	sourceTypeKBEntry  = "kb_entry"

	// kbSearchOversampleFactor widens the initial vector-seed search when tags
	// scope the query (CD-KB-SEARCH-TAG-FILTER / EP-ADHOC-PROBLEM-CATALOG): the
	// unfiltered top-`limit` seeds could be entirely out-of-scope, starving a
	// true in-scope match ranked lower purely on raw embedding similarity.
	// Filtering happens after BFS expansion, on the full entries map, so this
	// only needs to widen step 1's seed search, not every intermediate step.
	kbSearchOversampleFactor = 4
)

// KBSearchService implements BFS-augmented semantic search over the KB graph.
// It combines vector similarity (initial seeds) with semantic_links traversal
// to surface REFINES chains and CONTRADICTS tensions.
type KBSearchService struct {
	repo    kb.KBRepository
	rag     RAGIndexer
	links   memory.SemanticLinkReader
	actlog  memory.ActivationLogger
}

// NewKBSearchService constructs a KBSearchService.
func NewKBSearchService(repo kb.KBRepository, rag RAGIndexer, links memory.SemanticLinkReader, actlog memory.ActivationLogger) *KBSearchService {
	return &KBSearchService{repo: repo, rag: rag, links: links, actlog: actlog}
}

// KBMatch is a single result node with its traversal links.
type KBMatch struct {
	Entry       kb.KBEntry          `json:"entry"`
	Score       float64             `json:"score"`
	Links       []*memory.SemanticLink `json:"links,omitempty"`
	NeedsReview bool                `json:"needs_review,omitempty"`
}

// ConflictingPair surfaces two entries connected by a CONTRADICTS link.
type ConflictingPair struct {
	EntryA       kb.KBEntry `json:"entry_a"`
	EntryB       kb.KBEntry `json:"entry_b"`
	ConflictNote string     `json:"conflict_note"`
}

// KBSearchResult is the full BFS search result.
type KBSearchResult struct {
	Matches        []KBMatch         `json:"matches"`
	Contradictions []ConflictingPair `json:"contradictions,omitempty"`
}

// Search seeds from vector similarity, expands via BFS over semantic_links up
// to depth hops, deduplicates by max cumulative weight, and separates REFINES
// matches from CONTRADICTS pairs. Calls ActivationLogger on every returned entry.
//
// tags optionally scopes the result to entries carrying every tag listed
// (CD-KB-SEARCH-TAG-FILTER): the initial vector-seed search is oversampled by
// kbSearchOversampleFactor so scoping doesn't starve true in-scope matches,
// and every match (seed or BFS-expanded neighbor) is filtered before being
// returned. An empty/nil tags leaves behaviour identical to before this
// parameter existed.
func (s *KBSearchService) Search(ctx context.Context, workspaceID, query string, depth, limit int, tags []string) (KBSearchResult, error) {
	if depth <= 0 {
		depth = defaultSearchDepth
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}

	seedLimit := limit
	if len(tags) > 0 {
		seedLimit = limit * kbSearchOversampleFactor
	}

	// Step 1: vector seeds.
	seedIDs, err := s.rag.Search(ctx, workspaceID, query, seedLimit)
	if err != nil {
		return KBSearchResult{}, fmt.Errorf("kb_search: vector search: %w", err)
	}

	// Step 2: BFS with cumulative weight dedup.
	type bfsNode struct {
		id    string
		depth int
		cumW  float64
	}
	weights := make(map[string]float64, len(seedIDs)*4)
	queue := make([]bfsNode, 0, len(seedIDs))
	for _, id := range seedIDs {
		weights[id] = 1.0
		queue = append(queue, bfsNode{id, 0, 1.0})
	}

	entries := make(map[string]kb.KBEntry)
	entryLinks := make(map[string][]*memory.SemanticLink)

	for i := 0; i < len(queue); i++ {
		n := queue[i]

		if _, loaded := entries[n.id]; !loaded {
			e, err := s.repo.Get(ctx, n.id)
			if err != nil {
				continue
			}
			entries[n.id] = e
		}

		if n.depth >= depth {
			continue
		}

		src, _ := s.links.ListBySource(ctx, workspaceID, sourceTypeKBEntry, n.id)
		tgt, _ := s.links.ListByTarget(ctx, workspaceID, sourceTypeKBEntry, n.id)
		all := append(src, tgt...)
		entryLinks[n.id] = all

		for _, l := range all {
			neighbor := l.TargetID
			if l.TargetID == n.id {
				neighbor = l.SourceID
			}
			cumW := n.cumW + l.Weight
			if existing, seen := weights[neighbor]; !seen || cumW > existing {
				weights[neighbor] = cumW
				queue = append(queue, bfsNode{neighbor, n.depth + 1, cumW})
			}
		}
	}

	// Step 3: build ordered matches (by cumW desc).
	type scored struct {
		id   string
		cumW float64
	}
	ranked := make([]scored, 0, len(entries))
	for id := range entries {
		ranked = append(ranked, scored{id, weights[id]})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].cumW > ranked[j].cumW })

	matches := make([]KBMatch, 0, len(ranked))
	for _, s := range ranked {
		e := entries[s.id]
		if !hasAllTags(e.Tags, tags) {
			continue
		}
		links := entryLinks[s.id]
		var refines []*memory.SemanticLink
		for _, l := range links {
			if l.Kind == kindRefines {
				refines = append(refines, l)
			}
		}
		matches = append(matches, KBMatch{
			Entry:       e,
			Score:       s.cumW,
			Links:       refines,
			NeedsReview: e.NeedsReview,
		})
	}

	// Step 4: surface CONTRADICTS pairs.
	seen := make(map[string]bool)
	var contradictions []ConflictingPair
	for _, links := range entryLinks {
		for _, l := range links {
			if l.Kind != kindContradicts {
				continue
			}
			pairKey := pairID(l.SourceID, l.TargetID)
			if seen[pairKey] {
				continue
			}
			seen[pairKey] = true
			eA, okA := entries[l.SourceID]
			eB, okB := entries[l.TargetID]
			if !okA || !okB {
				continue
			}
			contradictions = append(contradictions, ConflictingPair{
				EntryA:       eA,
				EntryB:       eB,
				ConflictNote: eB.CounterConditions,
			})
		}
	}

	// Step 5: activation log (retrieval signal for Hebbian — CD-929).
	if s.actlog != nil {
		ids := make([]string, 0, len(entries))
		for id := range entries {
			ids = append(ids, id)
		}
		_ = s.actlog.Log(ctx, &memory.ActivationEvent{
			ID:          uuid.NewString(),
			KBEntryIDs:  ids,
			Outcome:     "inconclusive",
			CreatedAt:   time.Now().UTC(),
		})
	}

	return KBSearchResult{Matches: matches, Contradictions: contradictions}, nil
}

// KBPrior is a lightweight KB result used for session-start enrichment.
type KBPrior struct {
	EntryID    string  `json:"entry_id"`
	Title      string  `json:"title"`       // first 80 chars of problem
	Confidence float32 `json:"confidence"`
	Snippet    string  `json:"snippet"`     // first 200 chars of solution
	LinksCount int     `json:"links_count"`
}

// SearchPriors runs BFS search and returns the top-limit entries above threshold
// as lightweight KBPrior items. Designed for low-latency session enrichment.
func (s *KBSearchService) SearchPriors(ctx context.Context, workspaceID, query string, threshold float64, limit int) ([]KBPrior, error) {
	result, err := s.Search(ctx, workspaceID, query, defaultSearchDepth, limit*2, nil)
	if err != nil {
		return nil, err
	}
	var priors []KBPrior
	for _, m := range result.Matches {
		if m.Score < threshold {
			continue
		}
		priors = append(priors, KBPrior{
			EntryID:    m.Entry.ID,
			Title:      truncate(m.Entry.Problem, 80),
			Confidence: m.Entry.Confidence,
			Snippet:    kbsTruncate(m.Entry.Solution, 200),
			LinksCount: len(m.Links),
		})
		if len(priors) >= limit {
			break
		}
	}
	return priors, nil
}

func kbsTruncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

// hasAllTags reports whether entryTags contains every tag in want. An empty
// want always matches — the default, unscoped behaviour.
func hasAllTags(entryTags, want []string) bool {
	for _, w := range want {
		found := false
		for _, t := range entryTags {
			if t == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// pairID returns a stable dedup key for a CONTRADICTS pair regardless of direction.
func pairID(a, b string) string {
	if a < b {
		return a + ":" + b
	}
	return b + ":" + a
}
