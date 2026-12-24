package oracleconsult

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// TestConsult_OracleMiss_ToolAdvisorHit_BecomesCoveredWithAdvisorTool covers
// CT-CONSULT-2 AC2: oracle-search misses the threshold, but tool-advisor's
// own top match clears the SAME threshold, so the response becomes covered
// with proxima_acao.tool taken from the advisor match — no fabricated
// exemplo_params, no "not covered" shape.
func TestConsult_OracleMiss_ToolAdvisorHit_BecomesCoveredWithAdvisorTool(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("unrelated-guide#0", "unrelated-tool", "overview", "Nada a ver com a pergunta.", 0.2),
	}}
	advisor := &fakeToolAdvisor{matches: []ToolMatch{
		{Name: "workspace_kb-search", Description: "Busca entradas de KB do workspace.", Score: 0.88},
		{Name: "workspace_tip-search", Description: "Busca dicas do workspace.", Score: 0.5},
	}}
	svc := NewConsultService(oracle, nil, nil, advisor, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "como buscar entradas de kb"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Covered {
		t.Fatalf("expected covered=true via tool-advisor fallback, got %+v", resp)
	}
	if resp.ProximaAcao == nil || resp.ProximaAcao.Tool != "workspace_kb-search" {
		t.Fatalf("expected proxima_acao.tool=workspace_kb-search from advisor top match, got %+v", resp.ProximaAcao)
	}
	if len(resp.ProximaAcao.ExemploParams) != 0 {
		t.Fatalf("expected no fabricated exemplo_params from an advisor-only match, got %+v", resp.ProximaAcao.ExemploParams)
	}
	if !strings.Contains(resp.Racional, "workspace_kb-search") {
		t.Fatalf("expected racional to cite the advisor match, got %q", resp.Racional)
	}
	if !contains(resp.Fontes, "tool-advisor:workspace_kb-search") {
		t.Fatalf("expected fontes to cite tool-advisor:workspace_kb-search, got %v", resp.Fontes)
	}
	if !contains(resp.Alternativas, "tool-advisor:workspace_tip-search") {
		t.Fatalf("expected alternativas to list the other advisor match, got %v", resp.Alternativas)
	}
	if contains(resp.Alternativas, "tool-advisor:workspace_kb-search") {
		t.Fatalf("expected the chosen top match NOT duplicated into alternativas, got %v", resp.Alternativas)
	}
	if advisor.calls != 1 {
		t.Fatalf("expected tool-advisor called exactly once, got %d", advisor.calls)
	}
}

// TestConsult_OracleCovered_ToolAdvisorEnrichesAlternativasExcludingTopTool
// covers CT-CONSULT-2 AC3: when oracle already covers the intent,
// tool-advisor matches are additive enrichment in alternativas/fontes,
// deduplicated against the tool the oracle path already chose.
func TestConsult_OracleCovered_ToolAdvisorEnrichesAlternativasExcludingTopTool(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("guide#0", "some-tool", "overview", "Overview do some-tool.", 0.9),
	}}
	advisor := &fakeToolAdvisor{matches: []ToolMatch{
		{Name: "some-tool", Description: "Duplicado do topTool, deve ser ignorado.", Score: 0.95},
		{Name: "another-tool", Description: "Ferramenta adicional sugerida pelo advisor.", Score: 0.7},
	}}
	svc := NewConsultService(oracle, nil, nil, advisor, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "algo"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Covered || resp.ProximaAcao == nil || resp.ProximaAcao.Tool != "some-tool" {
		t.Fatalf("expected the oracle path to remain decisive, got %+v", resp)
	}
	if contains(resp.Alternativas, "tool-advisor:some-tool") {
		t.Fatalf("expected topTool NOT duplicated into alternativas via advisor, got %v", resp.Alternativas)
	}
	if !contains(resp.Alternativas, "tool-advisor:another-tool") {
		t.Fatalf("expected advisor's additional tool folded into alternativas, got %v", resp.Alternativas)
	}
	if !contains(resp.Fontes, "tool-advisor:another-tool") {
		t.Fatalf("expected advisor's additional tool folded into fontes, got %v", resp.Fontes)
	}
	if contains(resp.Fontes, "tool-advisor:some-tool") {
		t.Fatalf("expected topTool NOT duplicated into fontes via advisor, got %v", resp.Fontes)
	}
}

// TestConsult_OracleMiss_ToolAdvisorAlsoMisses_StaysNotCovered covers
// CT-CONSULT-2 AC4: when BOTH oracle-search and tool-advisor fail to clear
// the threshold, the honest "not covered" shape stays exactly as it was
// pre-CT-CONSULT-2 — no partial proxima_acao leaks through.
func TestConsult_OracleMiss_ToolAdvisorAlsoMisses_StaysNotCovered(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("unrelated-guide#0", "unrelated-tool", "overview", "Nada a ver com a pergunta.", 0.2),
	}}
	advisor := &fakeToolAdvisor{matches: []ToolMatch{
		{Name: "weak-match", Description: "Match fraco.", Score: 0.3},
	}}
	writer := newFakeMissWriter()
	recorder := oraclemiss.NewMissRecorder(writer, 0)
	svc := NewConsultService(oracle, nil, nil, advisor, nil, recorder, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "pergunta sem resposta boa", WorkspaceID: "ws1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Covered || !resp.MissRegistrado || resp.Sugestao != "fallback humano" ||
		resp.ProximaAcao != nil || resp.Racional != "" || len(resp.ErrosComuns) != 0 ||
		len(resp.Alternativas) != 0 || len(resp.Fontes) != 0 || resp.Lifecycle != nil {
		t.Fatalf("expected the honest miss shape unchanged even with a weak advisor match, got %+v", resp)
	}
	select {
	case m := <-writer.saved:
		if m.Query != "pergunta sem resposta boa" || m.WorkspaceID != "ws1" {
			t.Fatalf("expected miss recorded for the exact intent/workspace, got %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected MissRecorder to persist the miss, but SaveMiss was never called")
	}
}

// TestConsult_OracleMiss_ToolAdvisorTopMatchHasEmptyName_StaysNotCovered is a
// regression test for a production bug: the general-purpose index behind
// tool-advisor is not curated exclusively for tools — it also surfaces
// code/test symbols with no tool name. A high-scoring match whose Name is
// empty (e.g. "s__/KnowledgeBaseIntegration.test.Math.random") must NOT be
// accepted as coverage just because it cleared the score threshold; an empty
// proxima_acao.tool would otherwise leak into a "covered" response.
func TestConsult_OracleMiss_ToolAdvisorTopMatchHasEmptyName_StaysNotCovered(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("unrelated-guide#0", "unrelated-tool", "overview", "Nada a ver com a pergunta.", 0.2),
	}}
	advisor := &fakeToolAdvisor{matches: []ToolMatch{
		{Name: "", Description: "s__/KnowledgeBaseIntegration.test.Math.random", Score: 0.48},
	}}
	writer := newFakeMissWriter()
	recorder := oraclemiss.NewMissRecorder(writer, 0)
	svc := NewConsultService(oracle, nil, nil, advisor, nil, recorder, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "pergunta completamente aleatoria sobre culinaria japonesa"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Covered || !resp.MissRegistrado || resp.Sugestao != "fallback humano" || resp.ProximaAcao != nil {
		t.Fatalf("expected honest miss shape when advisor's top match has an empty Name, got %+v", resp)
	}
}

// TestConsult_ToolAdvisorNil_BehavesExactlyLikePreCT2 pins CT-CONSULT-2 AC4's
// nil-safety requirement explicitly: a ConsultService wired without any
// ToolAdvisor never calls it (obviously) and produces the identical honest
// miss shape CT-CONSULT-1 always produced.
func TestConsult_ToolAdvisorNil_BehavesExactlyLikePreCT2(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("unrelated-guide#0", "unrelated-tool", "overview", "Nada a ver.", 0.2),
	}}
	svc := NewConsultService(oracle, nil, nil, nil, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "pergunta sem resposta boa"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Covered || resp.ProximaAcao != nil {
		t.Fatalf("expected not-covered honest shape with nil ToolAdvisor, got %+v", resp)
	}
}

