package rag

import (
	"sort"
	"strings"
)

const (
	// DefaultContextPackTokens is the default strict token budget for context.pack.
	DefaultContextPackTokens = 2000
	// MaxContextPackTokens caps caller-supplied context.pack budgets.
	MaxContextPackTokens = 8000
)

// ContextPackRequest selects the target artifact and token budget for context assembly.
type ContextPackRequest struct {
	WorkspaceID        string   `json:"workspace_id"`
	CardID             string   `json:"card_id,omitempty"`
	Symbol             string   `json:"symbol,omitempty"`
	ProblemID          string   `json:"problem_id,omitempty"`
	Topic              string   `json:"topic,omitempty"`
	Query              string   `json:"query,omitempty"`
	Consult            []string `json:"consult,omitempty"`
	IncludePrecheck    bool     `json:"include_precheck,omitempty"`
	MaxTokens          int      `json:"max_tokens,omitempty"`
	IncludeBlastRadius bool     `json:"include_blast_radius,omitempty"`
}

// PackPrecheck summarizes an optional episodic risk precheck for a ContextPack.
type PackPrecheck struct {
	Verdict    string   `json:"verdict"`
	RiskBP     int      `json:"risk_bp"`
	JEPALoaded int      `json:"jepa_loaded,omitempty"`
	Antigens   []string `json:"antigens,omitempty"`
	Source     string   `json:"source,omitempty"`
}

// PackItem is a single prioritized evidence entry eligible for inclusion in a ContextPack.
type PackItem struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // objective, problem, business_rule, invariant, decision, code_entity, blast_radius, kb_lesson, episodic_antipattern, episodic_resident, episodic_lesson, episodic_peer
	Title       string `json:"title,omitempty"`
	Content     string `json:"content"`
	EvidenceRef string `json:"evidence_ref,omitempty"`
	Priority    int    `json:"priority"`
	TokenCount  int    `json:"token_count"`
}

// ContextPack is the categorized, strictly budgeted response of context.pack.
type ContextPack struct {
	WorkspaceID       string        `json:"workspace_id"`
	Target            string        `json:"target"`
	Objectives        []PackItem    `json:"objectives,omitempty"`
	Problems          []PackItem    `json:"problems,omitempty"`
	BusinessRules     []PackItem    `json:"business_rules,omitempty"`
	Decisions         []PackItem    `json:"decisions,omitempty"`
	CodeEntities      []PackItem    `json:"code_entities,omitempty"`
	BlastRadius       []PackItem    `json:"blast_radius,omitempty"`
	KBLessons         []PackItem    `json:"kb_lessons,omitempty"`
	EpisodicAntigens  []PackItem    `json:"episodic_antigens,omitempty"`
	ResidentMemory    []PackItem    `json:"resident_memory,omitempty"`
	EpisodicLessons   []PackItem    `json:"episodic_lessons,omitempty"`
	PeerConsultations []PackItem    `json:"peer_consultations,omitempty"`
	Precheck          *PackPrecheck `json:"precheck,omitempty"`
	TotalTokens       int           `json:"total_tokens"`
	BudgetTokens      int           `json:"budget_tokens"`
	TrimmedCount      int           `json:"trimmed_count"`
	Refs              []string      `json:"refs,omitempty"`
	Warnings          []string      `json:"warnings,omitempty"`
}

// NormalizeContextPackBudget clamps budget into [1, MaxContextPackTokens].
func NormalizeContextPackBudget(budget int) int {
	if budget <= 0 {
		return DefaultContextPackTokens
	}
	if budget > MaxContextPackTokens {
		return MaxContextPackTokens
	}
	return budget
}

// EstimatePackItemTokens estimates token usage when TokenCount is not precomputed.
func EstimatePackItemTokens(item PackItem) int {
	if item.TokenCount > 0 {
		return item.TokenCount
	}
	raw := len(item.ID) + len(item.Title) + len(item.Content) + len(item.EvidenceRef)
	if raw == 0 {
		return 1
	}
	return (raw + 3) / 4
}

// AssembleBudgetedPack deduplicates by ID, sorts deterministically by
// (Priority desc, ID asc), and greedily packs items without exceeding budget.
// Every returned item and ref originates strictly from items.
func AssembleBudgetedPack(items []PackItem, budget int) (kept []PackItem, trimmed int, totalTokens int, refs []string) {
	budget = NormalizeContextPackBudget(budget)
	if len(items) == 0 {
		return nil, 0, 0, nil
	}

	dedup := make(map[string]PackItem, len(items))
	for _, it := range items {
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		it.ID = id
		it.TokenCount = EstimatePackItemTokens(it)
		prev, exists := dedup[id]
		if !exists || it.Priority > prev.Priority {
			dedup[id] = it
		}
	}

	candidates := make([]PackItem, 0, len(dedup))
	for _, it := range dedup {
		candidates = append(candidates, it)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority > candidates[j].Priority
		}
		return candidates[i].ID < candidates[j].ID
	})

	refSeen := make(map[string]struct{})
	for _, it := range candidates {
		if totalTokens+it.TokenCount <= budget {
			kept = append(kept, it)
			totalTokens += it.TokenCount
			ref := strings.TrimSpace(it.EvidenceRef)
			if ref != "" {
				if _, seen := refSeen[ref]; !seen {
					refSeen[ref] = struct{}{}
					refs = append(refs, ref)
				}
			}
		} else {
			trimmed++
		}
	}
	return kept, trimmed, totalTokens, refs
}

// AssignPackItems partitions packed items into the categorized ContextPack slices.
func (p *ContextPack) AssignPackItems(items []PackItem) {
	for _, it := range items {
		switch strings.ToLower(strings.TrimSpace(it.Category)) {
		case "objective":
			p.Objectives = append(p.Objectives, it)
		case "problem":
			p.Problems = append(p.Problems, it)
		case "business_rule", "invariant", "constraint":
			p.BusinessRules = append(p.BusinessRules, it)
		case "decision":
			p.Decisions = append(p.Decisions, it)
		case "code_entity":
			p.CodeEntities = append(p.CodeEntities, it)
		case "blast_radius":
			p.BlastRadius = append(p.BlastRadius, it)
		case "episodic_antipattern":
			p.EpisodicAntigens = append(p.EpisodicAntigens, it)
		case "episodic_resident":
			p.ResidentMemory = append(p.ResidentMemory, it)
		case "episodic_lesson":
			p.EpisodicLessons = append(p.EpisodicLessons, it)
		case "episodic_peer":
			p.PeerConsultations = append(p.PeerConsultations, it)
		default:
			p.KBLessons = append(p.KBLessons, it)
		}
	}
}
