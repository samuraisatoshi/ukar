// Package oracleconsult implements the deterministic oracle.consult wizard:
// given a free-text intent from a lost agent, it produces ONE dense
// operational briefing by orchestrating retrieval services that already
// exist elsewhere in the codebase (oracle-search, workspace KB/tip search,
// kanban next-step). This layer performs ZERO LLM inference — it is pure,
// deterministic data orchestration. Every field in ConsultResponse is
// extracted verbatim from chunks/entries actually returned by the ports
// below; nothing here fabricates a tool name or a parameter.
//
// Ports below are intentionally narrow (ISP): each is a single-method
// subset of an existing, richer application service (RAGService,
// KBSearchService/KBSvc, TipSvc, GovernanceService/GovSvc). None of those
// existing interfaces are modified — ConsultService depends only on the one
// method it actually calls, and the concrete services already satisfy these
// ports structurally (Go interface satisfaction), exactly like every other
// HTTP-layer port in this codebase (see kbhttp.KBSvc, kbhttp.TipSvc,
// kbhttp.GovSvc). ToolAdvisor (CT-CONSULT-2) is the one exception: it models
// the tool-advisor OPERATION (httpapi.ToolAdvisorHandlers.handleAdvise),
// not the raw httpapi.RAGService.Search it wraps, so a thin adapter — not
// direct structural satisfaction — is expected to bridge the two; see the
// type's own doc comment.
package oracleconsult

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// OracleSearcher is the minimal port for oracle-search retrieval. It mirrors
// rag.RAGService.SearchOracle exactly, so *ragapp.Service satisfies it
// without an adapter.
type OracleSearcher interface {
	SearchOracle(ctx context.Context, query string, k int) ([]domrag.Result, error)
}

// KBSearcher is the minimal port for workspace.kb-search. It mirrors
// kbapp.KBService.Search exactly, so the concrete service satisfies it
// without an adapter. Optional collaborator: a ConsultService without one
// simply skips workspace KB enrichment.
type KBSearcher interface {
	Search(ctx context.Context, workspaceID, query string, k int, tags []string) ([]kb.KBEntry, error)
}

// TipSearcher is the minimal port for workspace.tip-search. It mirrors
// tipapp.TipService.Search exactly, so the concrete service satisfies it
// without an adapter. Optional collaborator: a ConsultService without one
// simply skips workspace tip enrichment.
type TipSearcher interface {
	Search(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error)
}

// CardNextStepper is the minimal port for the kanban lifecycle oracle. It
// mirrors kbapp.GovernanceService.NextStep exactly, so the concrete service
// satisfies it without an adapter. Optional collaborator: when a lifecycle
// intent names no wired card, or no CardNextStepper is configured, the
// consult pipeline still returns lifecycle guidance without calling it.
type CardNextStepper interface {
	NextStep(ctx context.Context, cardID string) (kanban.Action, error)
}

// ToolMatch is the minimal shape returned by a ToolAdvisor lookup. It
// mirrors httpapi.toolMatch{Name, Description, Score} field-for-field —
// both are populated from the exact same rag chunk data
// (domrag.Result.Chunk.Metadata["tool_name"]/Text and Result.Score) that
// httpapi.ToolAdvisorHandlers.handleAdvise already maps in
// internal/infra/httpapi/tool_advisor.go.
type ToolMatch struct {
	Name        string
	Description string
	Score       float64
}

// ToolAdvisor is the minimal port for tool-advisor's semantic intent→tools
// routing (POST /tools/tool-advisor). CT-CONSULT-2 uses it two ways: as a
// MISS FALLBACK (oracle-search missed but a strong advisor match still
// answers the intent) and as ENRICHMENT (oracle already covered; extra
// advisor matches feed alternativas/fontes). Optional collaborator: nil
// disables both — ConsultService then behaves exactly as it did before this
// port existed (CT-CONSULT-1).
type ToolAdvisor interface {
	Advise(ctx context.Context, intent string, k int) ([]ToolMatch, error)
}
