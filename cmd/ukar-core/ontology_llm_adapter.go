package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const (
	maxMineSymbolsPerModule = 12
	maxProposalsPerModule   = 4
)

var (
	symbolEvidenceRE = regexp.MustCompile(`\(([^():\s]+:[0-9]+)\)\s*$`)
	jsonFenceRE      = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")
)

type ontologyLLMProposalAdapter struct {
	llm domaininference.LocalInference
}

func newOntologyLLMProposalAdapter(llm domaininference.LocalInference) *ontologyLLMProposalAdapter {
	if llm == nil {
		return nil
	}
	return &ontologyLLMProposalAdapter{llm: llm}
}

type rawProposal struct {
	NodeID      string `json:"node_id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Description string `json:"description"`
	SymbolFQN   string `json:"symbol_fqn"`
	EvidenceRef string `json:"evidence_ref"`
}

func (a *ontologyLLMProposalAdapter) ProposeForModule(ctx context.Context, _ string, moduleName string, symbols []string) ([]ontoapp.ProposedBinding, error) {
	if a == nil || a.llm == nil || len(symbols) == 0 {
		return nil, nil
	}
	allowed := make(map[string]struct{}, len(symbols))
	for _, s := range symbols {
		if m := symbolEvidenceRE.FindStringSubmatch(s); m != nil {
			allowed[m[1]] = struct{}{}
		}
	}

	temp := 0.0
	prompt := buildOntologyMinePrompt(moduleName, symbols)
	raw, err := a.llm.Complete(ctx, domaininference.CompletionRequest{
		System:      "Return only a strict JSON array of domain ontology proposals. Never invent file:line citations.",
		Prompt:      prompt,
		MaxTokens:   700,
		Temperature: &temp,
	})
	if err != nil {
		return nil, err
	}
	return parseOntologyProposals(raw, allowed), nil
}

func buildOntologyMinePrompt(moduleName string, symbols []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Module: %s\n", moduleName)
	b.WriteString("Symbols (copy evidence_ref verbatim from parentheses):\n")
	for _, s := range symbols {
		fmt.Fprintf(&b, "- %s\n", s)
	}
	fmt.Fprintf(&b, "\nEmit up to %d JSON objects in an array with keys: node_id, kind (business_rule|invariant|constraint|capability), title, description, symbol_fqn, evidence_ref. Every evidence_ref must match one exact file:line listed above.", maxProposalsPerModule)
	return b.String()
}

func parseOntologyProposals(raw string, allowed map[string]struct{}) []ontoapp.ProposedBinding {
	cleaned := strings.TrimSpace(raw)
	if m := jsonFenceRE.FindStringSubmatch(cleaned); m != nil {
		cleaned = strings.TrimSpace(m[1])
	}
	if start := strings.IndexByte(cleaned, '['); start >= 0 {
		if end := strings.LastIndexByte(cleaned, ']'); end > start {
			cleaned = cleaned[start : end+1]
		}
	}

	var parsed []rawProposal
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil
	}

	var out []ontoapp.ProposedBinding
	for _, p := range parsed {
		if len(out) >= maxProposalsPerModule {
			break
		}
		ev := strings.TrimSpace(p.EvidenceRef)
		if _, ok := allowed[ev]; !ok {
			// Reject hallucinated or out-of-scope file:line citations.
			continue
		}
		kind := ontodomain.NodeKind(strings.TrimSpace(p.Kind))
		switch kind {
		case ontodomain.NodeBusinessRule, ontodomain.NodeInvariant, ontodomain.NodeConstraint, ontodomain.NodeCapability:
		default:
			continue
		}
		id := strings.TrimSpace(p.NodeID)
		title := strings.TrimSpace(p.Title)
		if id == "" || title == "" {
			continue
		}
		out = append(out, ontoapp.ProposedBinding{
			NodeID:      id,
			Kind:        kind,
			Title:       title,
			Description: strings.TrimSpace(p.Description),
			SymbolFQN:   strings.TrimSpace(p.SymbolFQN),
			EvidenceRef: ev,
		})
	}
	return out
}

type pgUnmappedModuleReader struct {
	pool   *pgxpool.Pool
	wsRepo workspaceRootReader
}

func (r *pgUnmappedModuleReader) ListUnmappedModules(ctx context.Context, ws, moduleFilter string, maxModules int) ([]ontoapp.UnmappedModule, error) {
	if r == nil || r.pool == nil {
		return nil, nil
	}
	roots := resolveWorkspaceRoots(ctx, r.wsRepo, ws)
	rows, err := r.pool.Query(ctx, `
		SELECT e.fqn, e.kind, COALESCE(e.file,''), COALESCE(e.line,0), COALESCE(e.content_hash,'')
		FROM dm_entities e
		WHERE e.workspace_id = $1
		  AND COALESCE(e.file,'') <> ''
		  AND COALESCE(e.line,0) > 0
		  AND NOT EXISTS (
			SELECT 1 FROM onto_edges oe
			WHERE oe.workspace_id = e.workspace_id
			  AND oe.to_kind = 'code_entity'
			  AND oe.to_id = e.fqn
		  )
		ORDER BY e.file, e.line
		LIMIT 5000`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	filter := strings.ToLower(strings.TrimSpace(moduleFilter))
	byMod := make(map[string][]ontoapp.UnmappedSymbol)
	for rows.Next() {
		var sym ontoapp.UnmappedSymbol
		if rows.Scan(&sym.FQN, &sym.Kind, &sym.File, &sym.Line, &sym.ContentHash) != nil {
			continue
		}
		rel := normalizeWorkspaceRelPathAny(roots, sym.File)
		if rel == "" || isTestFile(rel) {
			continue
		}
		sym.File = rel
		mod := deriveModuleKey(rel)
		if mod == "" {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(mod), filter) {
			continue
		}
		if len(byMod[mod]) < maxMineSymbolsPerModule {
			byMod[mod] = append(byMod[mod], sym)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]ontoapp.UnmappedModule, 0, len(byMod))
	for mod, syms := range byMod {
		out = append(out, ontoapp.UnmappedModule{ModuleName: mod, Symbols: syms})
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Symbols) != len(out[j].Symbols) {
			return len(out[i].Symbols) > len(out[j].Symbols)
		}
		return out[i].ModuleName < out[j].ModuleName
	})
	if maxModules > 0 && len(out) > maxModules {
		out = out[:maxModules]
	}
	return out, nil
}
