package ragapp

import (
	"context"
	"strings"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

const defaultEpisodicPackTimeout = 150 * time.Millisecond

// PackCardReader loads summary context for a Kanban card.
type PackCardReader interface {
	LoadCardPackItems(ctx context.Context, workspaceID, cardID string) ([]domrag.PackItem, error)
}

// PackOntologyReader loads ontology nodes and lineage linked to a root ID or symbol.
type PackOntologyReader interface {
	LoadOntologyPackItems(ctx context.Context, workspaceID, rootID string, isSymbol bool) ([]domrag.PackItem, error)
}

// PackBlastRadiusReader loads dependent symbols around a code entity.
type PackBlastRadiusReader interface {
	LoadBlastRadiusItems(ctx context.Context, workspaceID, symbol string) ([]domrag.PackItem, error)
}

// PackKBReader loads workspace KB lessons matching a target or query.
type PackKBReader interface {
	LoadKBPackItems(ctx context.Context, workspaceID, query string) ([]domrag.PackItem, error)
}

// PackKnowledgeSearcher runs federated search as a fallback or query supplement.
type PackKnowledgeSearcher interface {
	SearchPackItems(ctx context.Context, workspaceID, query string, maxTokens int) ([]domrag.PackItem, error)
}

// PackEpisodicReader optionally fetches consolidated episodic memory lessons.
// Callers leave it nil to run fully standalone with zero external dependency.
type PackEpisodicReader interface {
	LoadEpisodicPackItems(ctx context.Context, workspaceID, query string, maxTokens int) ([]domrag.PackItem, error)
}

// ContextPackPorts groups the minimal ports required by ContextPackService.
type ContextPackPorts struct {
	Cards     PackCardReader
	Ontology  PackOntologyReader
	Blast     PackBlastRadiusReader
	KB        PackKBReader
	Knowledge PackKnowledgeSearcher
	Episodic  PackEpisodicReader
}

// ContextPackService assembles a single-call, strictly budgeted ContextPack.
type ContextPackService struct {
	ports ContextPackPorts
}

// NewContextPackService creates a ContextPackService.
func NewContextPackService(ports ContextPackPorts) *ContextPackService {
	return &ContextPackService{ports: ports}
}

// Assemble gathers context across card, ontology, blast radius, KB, and federated search,
// isolating any partial backend error inside Warnings.
func (s *ContextPackService) Assemble(ctx context.Context, req domrag.ContextPackRequest) (domrag.ContextPack, error) {
	ws := strings.TrimSpace(req.WorkspaceID)
	if ws == "" {
		return domrag.ContextPack{}, ErrWorkspaceRequired
	}
	budget := domrag.NormalizeContextPackBudget(req.MaxTokens)
	target := resolvePackTarget(req)
	pack := domrag.ContextPack{
		WorkspaceID:  ws,
		Target:       target,
		BudgetTokens: budget,
	}

	var candidates []domrag.PackItem
	warn := func(source string, err error) {
		if err != nil {
			pack.Warnings = append(pack.Warnings, source+": "+err.Error())
		}
	}

	if req.CardID != "" && s.ports.Cards != nil {
		items, err := s.ports.Cards.LoadCardPackItems(ctx, ws, req.CardID)
		warn("cards", err)
		candidates = append(candidates, items...)
	}

	if s.ports.Ontology != nil {
		if req.CardID != "" {
			items, err := s.ports.Ontology.LoadOntologyPackItems(ctx, ws, req.CardID, false)
			warn("ontology_card", err)
			candidates = append(candidates, items...)
		}
		if req.ProblemID != "" {
			items, err := s.ports.Ontology.LoadOntologyPackItems(ctx, ws, req.ProblemID, false)
			warn("ontology_problem", err)
			candidates = append(candidates, items...)
		}
		if req.Symbol != "" {
			items, err := s.ports.Ontology.LoadOntologyPackItems(ctx, ws, req.Symbol, true)
			warn("ontology_symbol", err)
			candidates = append(candidates, items...)
		}
	}

	if req.IncludeBlastRadius && req.Symbol != "" && s.ports.Blast != nil {
		items, err := s.ports.Blast.LoadBlastRadiusItems(ctx, ws, req.Symbol)
		warn("blast_radius", err)
		candidates = append(candidates, items...)
	}

	kbQuery := strings.TrimSpace(req.Query)
	if kbQuery == "" {
		kbQuery = target
	}
	if kbQuery != "" && s.ports.KB != nil {
		items, err := s.ports.KB.LoadKBPackItems(ctx, ws, kbQuery)
		warn("kb", err)
		candidates = append(candidates, items...)
	}
	if kbQuery != "" && s.ports.Knowledge != nil {
		items, err := s.ports.Knowledge.SearchPackItems(ctx, ws, kbQuery, budget)
		warn("knowledge", err)
		candidates = append(candidates, items...)
	}
	if kbQuery != "" && s.ports.Episodic != nil {
		epCtx, cancel := context.WithTimeout(ctx, defaultEpisodicPackTimeout)
		items, err := s.ports.Episodic.LoadEpisodicPackItems(epCtx, ws, kbQuery, budget)
		cancel()
		warn("episodic", err)
		if err == nil {
			candidates = append(candidates, items...)
		}
	}

	kept, trimmed, total, refs := domrag.AssembleBudgetedPack(candidates, budget)
	pack.AssignPackItems(kept)
	pack.TotalTokens = total
	pack.TrimmedCount = trimmed
	pack.Refs = refs
	return pack, nil
}

func resolvePackTarget(req domrag.ContextPackRequest) string {
	switch {
	case strings.TrimSpace(req.CardID) != "":
		return strings.TrimSpace(req.CardID)
	case strings.TrimSpace(req.Symbol) != "":
		return strings.TrimSpace(req.Symbol)
	case strings.TrimSpace(req.ProblemID) != "":
		return strings.TrimSpace(req.ProblemID)
	default:
		return strings.TrimSpace(req.Query)
	}
}
