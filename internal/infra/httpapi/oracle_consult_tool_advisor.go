package httpapi

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/app/oracleconsult"
)

// oracleConsultToolAdvisorAdapter bridges the SAME RAGService port
// ToolAdvisorHandlers already uses (tool_advisor.go) into
// oracleconsult.ToolAdvisor (CT-CONSULT-3). It deliberately does NOT wrap
// ToolAdvisorHandlers itself — that type owns a request-scoped 24h response
// cache keyed by (intent, workspace_id) that is irrelevant to Consult's own
// synchronous fallback/enrichment call, and reusing it would mix two
// unrelated caching concerns. Nor does it re-implement the tool-advisor
// SEARCH: svc.Search below is the exact same RAGService.Search call
// ToolAdvisorHandlers.handleAdvise makes, against the exact same RAG index.
// The only code here is the trivial domrag.Result -> oracleconsult.ToolMatch
// field mapping that oracleconsult/ports.go's own doc comment anticipates
// every ToolAdvisor implementation must provide (Name from the
// tool_name/source metadata, Description from the chunk text, Score
// verbatim) — field-for-field identical to toolAdvisorResp's mapping in
// tool_advisor.go because both map the same domrag.Result shape.
type oracleConsultToolAdvisorAdapter struct {
	svc RAGService
}

// NewOracleConsultToolAdvisorAdapter constructs the CT-CONSULT-3 adapter,
// wiring oracleconsult.ToolAdvisor onto the already-deployed tool-advisor RAG
// search (deps.ragSvc in cmd/ukar-core) instead of standing up a second index
// or a duplicated advisor service.
func NewOracleConsultToolAdvisorAdapter(svc RAGService) oracleconsult.ToolAdvisor {
	return &oracleConsultToolAdvisorAdapter{svc: svc}
}

func (a *oracleConsultToolAdvisorAdapter) Advise(ctx context.Context, intent string, k int) ([]oracleconsult.ToolMatch, error) {
	results, err := a.svc.Search(ctx, intent, k)
	if err != nil {
		return nil, err
	}
	matches := make([]oracleconsult.ToolMatch, 0, len(results))
	for _, res := range results {
		name := res.Chunk.Metadata["tool_name"]
		if name == "" {
			name = res.Chunk.Metadata["source"]
		}
		matches = append(matches, oracleconsult.ToolMatch{
			Name:        name,
			Description: res.Chunk.Text,
			Score:       float64(res.Score),
		})
	}
	return matches, nil
}
