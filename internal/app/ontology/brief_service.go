package ontology

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const (
	// MaxBriefTokens caps rendered ontology knowledge briefs.
	MaxBriefTokens = 500
	maxBriefItems  = 6
)

// BriefInput selects the target and token budget for an ontology knowledge brief.
type BriefInput struct {
	WorkspaceID string
	Target      string
	TargetKind  string
	MaxTokens   int
}

// BriefItem is a compact projection of one ontology node inside a knowledge brief.
type BriefItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Criticality string `json:"criticality"`
	Quarantined bool   `json:"quarantined,omitempty"`
}

// KnowledgeBrief delivers domain rules, invariants, decisions, drift, and tests for a target.
type KnowledgeBrief struct {
	WorkspaceID     string      `json:"workspace_id"`
	Target          string      `json:"target,omitempty"`
	Rules           []BriefItem `json:"rules,omitempty"`
	Invariants      []BriefItem `json:"invariants,omitempty"`
	Constraints     []BriefItem `json:"constraints,omitempty"`
	Decisions       []BriefItem `json:"decisions,omitempty"`
	Capabilities    []BriefItem `json:"capabilities,omitempty"`
	Problems        []BriefItem `json:"problems,omitempty"`
	VerifiedByTests []string    `json:"verified_by_tests,omitempty"`
	DriftedEdges    []string    `json:"drifted_edges,omitempty"`
	TokenEstimate   int         `json:"token_estimate"`
	MaxTokens       int         `json:"max_tokens"`
	Truncated       bool        `json:"truncated"`
	Summary         string      `json:"summary"`
}

// BriefService synthesizes compact, proactive ontology briefs for agents and lifecycle tools.
type BriefService struct {
	svc *Service
}

// NewBriefService constructs a BriefService backed by svc.
func NewBriefService(svc *Service) *BriefService {
	if svc == nil {
		return nil
	}
	return &BriefService{svc: svc}
}

// BuildBrief gathers relevant ontology knowledge around Target and caps Summary at MaxTokens.
func (s *BriefService) BuildBrief(ctx context.Context, in BriefInput) (KnowledgeBrief, error) {
	ws := strings.TrimSpace(in.WorkspaceID)
	if ws == "" {
		return KnowledgeBrief{}, domain.ErrEmptyWorkspace
	}
	maxTokens := in.MaxTokens
	if maxTokens <= 0 || maxTokens > MaxBriefTokens {
		maxTokens = MaxBriefTokens
	}
	target := strings.TrimSpace(in.Target)
	brief := KnowledgeBrief{
		WorkspaceID: ws,
		Target:      target,
		MaxTokens:   maxTokens,
	}
	if s == nil || s.svc == nil {
		return brief, nil
	}

	nodesByID := make(map[string]domain.OntologyNode)
	testSet := make(map[string]struct{})
	driftSet := make(map[string]struct{})

	collectLineage := func(rk domain.EndpointKind, rid string) {
		lin, err := s.svc.Lineage(ctx, ws, rk, rid, domain.DirectionBoth, 2)
		if err != nil {
			return
		}
		for id, n := range lin.Nodes {
			if n.Status == domain.StatusDeprecated {
				continue
			}
			nodesByID[id] = n
		}
		for _, hop := range lin.Hops {
			if hop.Edge.Status == domain.StatusDrifted {
				driftSet[hop.Edge.ID] = struct{}{}
			}
			if hop.Edge.Kind == domain.RelVerifiedBy && hop.Edge.ToKind == domain.EndpointCodeEntity {
				testSet[hop.Edge.ToID] = struct{}{}
			}
		}
	}

	if target != "" {
		if tk := domain.EndpointKind(strings.TrimSpace(in.TargetKind)); tk.Valid() {
			collectLineage(tk, target)
		} else {
			collectLineage(domain.EndpointCodeEntity, target)
			collectLineage(domain.EndpointOntology, target)
			collectLineage(domain.EndpointKanbanCard, target)
			if strings.HasPrefix(strings.ToUpper(target), "CD-") {
				collectLineage(domain.EndpointOntology, "BR-CD-"+target)
			} else if strings.HasPrefix(strings.ToUpper(target), "EP-") {
				collectLineage(domain.EndpointOntology, "CAP-EP-"+target)
			}
		}
	}

	// Fall back to text matching (target or basename) when lineage is sparse or empty.
	if len(nodesByID) < 4 {
		queries := buildBriefQueries(target)
		for _, q := range queries {
			list, err := s.svc.QueryNodes(ctx, ws, domain.NodeFilter{Query: q, Limit: 30})
			if err != nil {
				continue
			}
			for _, n := range list {
				if n.Status == domain.StatusDeprecated {
					continue
				}
				nodesByID[n.ID] = n
			}
		}
	}

	// Inspect outgoing edges from collected ontology nodes because monotonic
	// upstream/downstream Lineage walks do not bounce from an ontology node to
	// its sibling verified_by test edges or drifted edges.
	for id := range nodesByID {
		edges, err := s.svc.ListEdges(ctx, ws, domain.EdgeFilter{
			FromKind: domain.EndpointOntology,
			FromID:   id,
			Limit:    20,
		})
		if err != nil {
			continue
		}
		for _, e := range edges {
			if e.Status == domain.StatusDrifted {
				driftSet[e.ID] = struct{}{}
			}
			if e.Kind == domain.RelVerifiedBy && e.ToKind == domain.EndpointCodeEntity {
				testSet[e.ToID] = struct{}{}
			}
		}
	}

	allNodes := make([]domain.OntologyNode, 0, len(nodesByID))
	for _, n := range nodesByID {
		allNodes = append(allNodes, n)
	}
	sort.Slice(allNodes, func(i, j int) bool {
		ci, cj := criticalityRank(allNodes[i].Criticality), criticalityRank(allNodes[j].Criticality)
		if ci != cj {
			return ci > cj
		}
		di, dj := allNodes[i].Status == domain.StatusDrifted, allNodes[j].Status == domain.StatusDrifted
		if di != dj {
			return di
		}
		return allNodes[i].ID < allNodes[j].ID
	})

	for _, n := range allNodes {
		item := BriefItem{
			ID:          n.ID,
			Kind:        string(n.Kind),
			Title:       clipRunes(n.Title, 96),
			Status:      string(n.Status),
			Criticality: string(n.Criticality),
			Quarantined: n.Metadata["quarantine"] == "proposed",
		}
		switch n.Kind {
		case domain.NodeBusinessRule:
			brief.Rules = appendCapped(brief.Rules, item, maxBriefItems)
		case domain.NodeInvariant:
			brief.Invariants = appendCapped(brief.Invariants, item, maxBriefItems)
		case domain.NodeConstraint:
			brief.Constraints = appendCapped(brief.Constraints, item, maxBriefItems)
		case domain.NodeDecision:
			brief.Decisions = appendCapped(brief.Decisions, item, maxBriefItems)
		case domain.NodeCapability:
			brief.Capabilities = appendCapped(brief.Capabilities, item, maxBriefItems)
		case domain.NodeProblem:
			brief.Problems = appendCapped(brief.Problems, item, maxBriefItems)
		}
	}

	for id := range testSet {
		brief.VerifiedByTests = append(brief.VerifiedByTests, id)
	}
	sort.Strings(brief.VerifiedByTests)
	if len(brief.VerifiedByTests) > maxBriefItems {
		brief.VerifiedByTests = brief.VerifiedByTests[:maxBriefItems]
	}

	for id := range driftSet {
		brief.DriftedEdges = append(brief.DriftedEdges, id)
	}
	sort.Strings(brief.DriftedEdges)
	if len(brief.DriftedEdges) > maxBriefItems {
		brief.DriftedEdges = brief.DriftedEdges[:maxBriefItems]
	}

	summary := renderKnowledgeBrief(brief)
	maxBytes := maxTokens * 4
	if len(summary) > maxBytes {
		summary = truncateBriefUTF8(summary, maxBytes)
		brief.Truncated = true
	}
	brief.Summary = summary
	brief.TokenEstimate = (len(summary) + 3) / 4
	return brief, nil
}

// BriefLines returns compact "[kind] ID: Title" bullets for compact-resume injection.
func (s *BriefService) BriefLines(ctx context.Context, workspaceID, target string, maxLines int) []string {
	if s == nil || s.svc == nil || strings.TrimSpace(workspaceID) == "" {
		return nil
	}
	if maxLines <= 0 {
		maxLines = 4
	}
	brief, err := s.BuildBrief(ctx, BriefInput{
		WorkspaceID: workspaceID,
		Target:      target,
		MaxTokens:   200,
	})
	if err != nil {
		return nil
	}
	groups := [][]BriefItem{brief.Invariants, brief.Constraints, brief.Rules, brief.Decisions, brief.Problems, brief.Capabilities}
	var out []string
	for _, g := range groups {
		for _, it := range g {
			if len(out) >= maxLines {
				return out
			}
			out = append(out, fmt.Sprintf("[%s] %s: %s", it.Kind, it.ID, clipRunes(it.Title, 80)))
		}
	}
	return out
}

func buildBriefQueries(target string) []string {
	target = strings.TrimSpace(target)
	if target == "" {
		return []string{""}
	}
	queries := []string{target}
	base := strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
	if base != "" && base != "." && base != "/" && base != target {
		queries = append(queries, base)
	}
	return queries
}

func renderKnowledgeBrief(b KnowledgeBrief) string {
	var sb strings.Builder
	writeSection := func(label string, items []BriefItem) {
		if len(items) == 0 {
			return
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(label + ":")
		for _, it := range items {
			tag := ""
			if it.Quarantined {
				tag = " [proposed]"
			}
			fmt.Fprintf(&sb, "\n- %s: %s%s", it.ID, it.Title, tag)
		}
	}
	if len(b.DriftedEdges) > 0 {
		sb.WriteString("DRIFTED:")
		for _, id := range b.DriftedEdges {
			fmt.Fprintf(&sb, "\n- %s", id)
		}
	}
	writeSection("INVARIANTS", b.Invariants)
	writeSection("CONSTRAINTS", b.Constraints)
	writeSection("RULES", b.Rules)
	writeSection("DECISIONS", b.Decisions)
	writeSection("PROBLEMS", b.Problems)
	writeSection("CAPABILITIES", b.Capabilities)
	if len(b.VerifiedByTests) > 0 {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("TESTS: " + strings.Join(b.VerifiedByTests, ", "))
	}
	return sb.String()
}

func appendCapped(dst []BriefItem, item BriefItem, capLen int) []BriefItem {
	if len(dst) >= capLen {
		return dst
	}
	return append(dst, item)
}

func criticalityRank(c domain.Criticality) int {
	switch c {
	case domain.CriticalityCritical:
		return 4
	case domain.CriticalityHigh:
		return 3
	case domain.CriticalityMedium:
		return 2
	case domain.CriticalityLow:
		return 1
	default:
		return 0
	}
}

func clipRunes(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-3]) + "..."
}

func truncateBriefUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		limit := maxBytes
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		return s[:limit]
	}
	limit := maxBytes - 3
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "..."
}
