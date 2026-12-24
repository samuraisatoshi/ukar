package oracleconsult

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// defaultOracleK is the number of oracle chunks requested per consult. It is
// larger than rag.oracle-search's own default (5) because the wizard needs
// several sibling chunks (overview + parameters + example + errors) of the
// SAME top-matched guide to be present in the result set to build a dense
// briefing, not just the single best chunk.
const defaultOracleK = 10

// defaultEnrichK bounds the workspace KB/tip searches (AC1b).
const defaultEnrichK = 5

// defaultAdvisorK bounds the tool-advisor lookup (CT-CONSULT-2), used both
// as a miss fallback and as covered-path enrichment.
const defaultAdvisorK = 8

// ConsultService is the deterministic oracle.consult wizard (CD-ORACLE-
// CONSULT-WIZARD / CT-CONSULT-1, CT-CONSULT-2). It answers "what should a
// lost agent do next?" by orchestrating existing retrieval services —
// oracle-search, optionally tool-advisor's semantic intent→tool routing,
// optionally workspace KB + tip search, and optionally the kanban lifecycle
// oracle — with ZERO LLM inference. Its only public entry point is Consult;
// every other method on this type is a private pipeline step.
type ConsultService struct {
	oracle      OracleSearcher
	kbSearch    KBSearcher               // optional; nil skips workspace KB enrichment
	tipSearch   TipSearcher              // optional; nil skips workspace tip enrichment
	toolAdvisor ToolAdvisor              // optional; nil skips tool-advisor fallback/enrichment
	kanban      CardNextStepper          // optional; nil skips the kanban next-step call
	misses      *oraclemiss.MissRecorder // optional; nil-safe, skips telemetry
	threshold   float64
}

// NewConsultService wires a ConsultService. kbSearch, tipSearch, toolAdvisor,
// kanbanSvc and misses are all optional (nil-safe) collaborators — a
// deployment without workspace KB/tip wiring, tool-advisor wiring, kanban
// wiring, or miss telemetry still answers oracle-only intents exactly as
// CT-CONSULT-1 did. threshold <= 0 falls back to oraclemiss.DefaultThreshold
// so the covered/not-covered decision made here — for BOTH oracle-search and
// the tool-advisor fallback (CT-CONSULT-2 reuses this one threshold, never
// defining a second bar) — matches exactly the miss detection
// rag.oracle-search already performs via MissRecorder.
func NewConsultService(oracle OracleSearcher, kbSearch KBSearcher, tipSearch TipSearcher, toolAdvisor ToolAdvisor, kanbanSvc CardNextStepper, misses *oraclemiss.MissRecorder, threshold float64) *ConsultService {
	if threshold <= 0 {
		threshold = oraclemiss.DefaultThreshold
	}
	return &ConsultService{
		oracle: oracle, kbSearch: kbSearch, tipSearch: tipSearch, toolAdvisor: toolAdvisor,
		kanban: kanbanSvc, misses: misses, threshold: threshold,
	}
}

// Consult is the single public entry point. It runs the deterministic
// pipeline documented on ConsultService and returns one dense briefing (or
// the honest "not covered" shape when neither oracle-search nor the
// tool-advisor fallback has a good answer).
func (s *ConsultService) Consult(ctx context.Context, req ConsultRequest) (ConsultResponse, error) {
	results, err := s.oracle.SearchOracle(ctx, req.Intent, defaultOracleK)
	if err != nil {
		return ConsultResponse{}, fmt.Errorf("oracleconsult: oracle search: %w", err)
	}

	var bestScore float64
	if len(results) > 0 {
		bestScore = float64(results[0].Score)
	}
	oracleCovered := len(results) > 0 && bestScore >= s.threshold

	// CT-CONSULT-2 AC2: tool-advisor is consulted here ONLY as a miss
	// fallback — when oracle itself missed. The covered branch below makes
	// its own, separate advisor call purely for enrichment (AC3); the two
	// calls are mutually exclusive on oracleCovered, so tool-advisor is
	// never queried twice for the same Consult call.
	var advisorMatches []ToolMatch
	if !oracleCovered && s.toolAdvisor != nil {
		if matches, aerr := s.toolAdvisor.Advise(ctx, req.Intent, defaultAdvisorK); aerr == nil {
			advisorMatches = matches
		}
	}
	var advisorTop *ToolMatch
	if len(advisorMatches) > 0 && advisorMatches[0].Score >= s.threshold && strings.TrimSpace(advisorMatches[0].Name) != "" {
		top := advisorMatches[0]
		advisorTop = &top
	}

	if !oracleCovered && advisorTop == nil {
		// Reuses the existing MissRecorder (CD-ORACLE-MISS-TELEMETRY) verbatim
		// instead of re-implementing miss persistence here. Both oracle AND
		// the tool-advisor fallback failed to clear the threshold (or no
		// ToolAdvisor is wired) — a genuine gap, not just an oracle guide gap.
		s.misses.RecordIfMiss(req.Intent, bestScore, len(results) > 0, req.WorkspaceID)
		return ConsultResponse{
			Covered:        false,
			MissRegistrado: s.misses != nil,
			Sugestao:       "fallback humano",
		}, nil
	}

	var resp ConsultResponse
	if oracleCovered {
		top := results[0]
		topTool := toolNameOf(top)
		resp = ConsultResponse{
			Covered:      true,
			ProximaAcao:  buildProximaAcao(results, topTool),
			Racional:     buildRacional(top),
			ErrosComuns:  buildErrosComuns(results, topTool),
			Alternativas: buildAlternativas(results, topTool),
			Fontes:       buildFontes(results, topTool),
		}
		if s.toolAdvisor != nil {
			// AC3: oracle already covered — tool-advisor runs purely as an
			// additional signal, excluding whatever tool oracle already
			// surfaced (topTool and every other tool already in results).
			if matches, aerr := s.toolAdvisor.Advise(ctx, req.Intent, defaultAdvisorK); aerr == nil {
				exclude := toolsInResults(results, topTool)
				resp.Alternativas = append(resp.Alternativas, advisorAlternativas(matches, exclude)...)
				resp.Fontes = append(resp.Fontes, advisorFontes(matches, exclude)...)
			}
		}
	} else {
		// AC2: oracle missed but the tool-advisor top match cleared the
		// threshold — that match becomes the covered answer.
		resp = buildAdvisorCoveredResponse(*advisorTop, advisorMatches)
	}

	kbEntries, tips := s.enrichFromWorkspace(ctx, req)
	resp.Alternativas = append(resp.Alternativas, kbTipAlternativas(kbEntries, tips)...)
	resp.Fontes = append(resp.Fontes, kbTipFontes(kbEntries, tips)...)

	if isLifecycleIntent(req.Intent) {
		s.applyLifecycle(ctx, req, &resp)
	}

	return resp, nil
}

// enrichFromWorkspace runs workspace.kb-search and workspace.tip-search when
// a workspace_id was supplied (AC1b). Both are best-effort: a search error
// is swallowed (enrichment is additive, never fatal to the core oracle
// answer) rather than failing the whole consult call.
func (s *ConsultService) enrichFromWorkspace(ctx context.Context, req ConsultRequest) ([]kb.KBEntry, []tip.Tip) {
	if req.WorkspaceID == "" {
		return nil, nil
	}
	var kbEntries []kb.KBEntry
	var tips []tip.Tip
	if s.kbSearch != nil {
		if entries, err := s.kbSearch.Search(ctx, req.WorkspaceID, req.Intent, defaultEnrichK, nil); err == nil {
			kbEntries = entries
		}
	}
	if s.tipSearch != nil {
		if ts, err := s.tipSearch.Search(ctx, req.WorkspaceID, req.Intent, defaultEnrichK); err == nil {
			tips = ts
		}
	}
	return kbEntries, tips
}

// applyLifecycle handles the kanban lifecycle branch (AC1c): when the intent
// names a CD-/EP- id and a CardNextStepper is wired, it calls the real
// kanban next-step oracle and lets its Action override proxima_acao/
// racional. When no id is present (or no CardNextStepper is wired), it
// still marks the response as a lifecycle match and points proxima_acao at
// the well-known kanban_next-step contract so the caller knows what to do
// once it identifies the card — without fabricating a card-specific action
// it has no data for.
func (s *ConsultService) applyLifecycle(ctx context.Context, req ConsultRequest, resp *ConsultResponse) {
	lc := &LifecycleMatch{Matched: true, CardID: extractCardID(req.Intent)}
	resp.Lifecycle = lc

	if lc.CardID != "" && s.kanban != nil {
		if action, err := s.kanban.NextStep(ctx, lc.CardID); err == nil {
			lc.Action = &action
			resp.ProximaAcao = &ProximaAcao{
				Tool:          nextStepTool(action),
				ExemploParams: map[string]string{"card_id": lc.CardID},
			}
			resp.Racional = fmt.Sprintf("kanban next-step para %s: %s", lc.CardID, action.Description)
			resp.Fontes = append(resp.Fontes, "kanban:"+lc.CardID)
			return
		}
	}
	resp.ProximaAcao = &ProximaAcao{
		Tool:          "kanban_next-step",
		ExemploParams: map[string]string{"card_id": "<CD-XXX ou EP-XXX detectado na intent>"},
	}
}

// nextStepTool prefers the Tool the governance Action itself names (when the
// FSM step maps to a concrete MCP tool); falls back to the generic
// kanban_next-step oracle name otherwise.
func nextStepTool(a kanban.Action) string {
	if a.Tool != "" {
		return a.Tool
	}
	return "kanban_next-step"
}

