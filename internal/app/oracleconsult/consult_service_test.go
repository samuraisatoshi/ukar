package oracleconsult

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

func contains(haystack []string, sub string) bool {
	for _, h := range haystack {
		if strings.Contains(h, sub) {
			return true
		}
	}
	return false
}

// TestConsult_Fixture_VaultReindexIntent_MatchesVaultReindexGuide is fixture
// 1 from CT-CONSULT-1: intent "como acompanhar o reindex do vault" must
// match the vault-reindex guide and cite rag_vault-reindex-status, with
// tool/params/errors/alternatives all traceable to the returned chunks.
func TestConsult_Fixture_VaultReindexIntent_MatchesVaultReindexGuide(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("vault-reindex-guide#0", "rag_vault-reindex-status", "overview", "Explica como acompanhar o status do reindex do vault.", 0.91),
		mkResult("vault-reindex-guide#1", "rag_vault-reindex-status", "parameters", "workspace_id: string (obrigatorio).", 0.85),
		mkResult("vault-reindex-guide#2", "rag_vault-reindex-status", "example", `rag_vault-reindex-status workspace_id="ws1"`, 0.80),
		mkResult("vault-reindex-guide#3", "rag_vault-reindex-status", "errors", "Erro comum: workspace_id ausente retorna 400.", 0.79),
		mkResult("other-guide#0", "some-other-tool", "overview", "Overview de outra ferramenta qualquer.", 0.60),
	}}
	svc := NewConsultService(oracle, nil, nil, nil, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "como acompanhar o reindex do vault"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Covered {
		t.Fatalf("expected covered response, got %+v", resp)
	}
	if resp.ProximaAcao == nil || resp.ProximaAcao.Tool != "rag_vault-reindex-status" {
		t.Fatalf("expected proxima_acao.tool=rag_vault-reindex-status, got %+v", resp.ProximaAcao)
	}
	if !strings.Contains(resp.ProximaAcao.ExemploParams["example"], "rag_vault-reindex-status") {
		t.Fatalf("expected exemplo_params.example to quote the guide's own example, got %q", resp.ProximaAcao.ExemploParams["example"])
	}
	if !strings.Contains(resp.Racional, "doc_id=vault-reindex-guide#0") {
		t.Fatalf("expected racional to cite the top chunk's doc_id, got %q", resp.Racional)
	}
	if len(resp.ErrosComuns) != 1 || !strings.Contains(resp.ErrosComuns[0], "workspace_id ausente") {
		t.Fatalf("expected erros_comuns to carry the guide's own errors section, got %v", resp.ErrosComuns)
	}
	if !contains(resp.Alternativas, "oracle:some-other-tool") {
		t.Fatalf("expected alternativas to list the other retrieved tool, got %v", resp.Alternativas)
	}
	if !contains(resp.Fontes, "oracle:vault-reindex-guide#0#overview") || !contains(resp.Fontes, "oracle:vault-reindex-guide#2#example") {
		t.Fatalf("expected fontes to trace back to the chunks actually used, got %v", resp.Fontes)
	}
}

// TestConsult_Fixture_CardNotMoving_FollowsLifecyclePathWithoutID is fixture
// 2 from CT-CONSULT-1: intent "meu card nao move para doing" carries no
// CD-/EP- id, so the lifecycle branch must still be taken (Lifecycle.Matched)
// but must not fabricate a card-specific action — it points at the generic
// kanban_next-step contract and never calls CardNextStepper.
func TestConsult_Fixture_CardNotMoving_FollowsLifecyclePathWithoutID(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("kanban-lifecycle-guide#0", "kanban_next-step", "overview", "Guia do ciclo de vida de cards no kanban.", 0.70),
	}}
	kb := &fakeKanban{action: kanban.Action{Description: "nao deveria ser chamado"}}
	svc := NewConsultService(oracle, nil, nil, nil, kb, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "meu card nao move para doing"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Lifecycle == nil || !resp.Lifecycle.Matched {
		t.Fatalf("expected lifecycle match, got %+v", resp.Lifecycle)
	}
	if resp.Lifecycle.CardID != "" {
		t.Fatalf("expected no card id extracted, got %q", resp.Lifecycle.CardID)
	}
	if resp.Lifecycle.Action != nil {
		t.Fatalf("expected no kanban action fabricated without a card id, got %+v", resp.Lifecycle.Action)
	}
	if kb.calls != 0 {
		t.Fatalf("expected CardNextStepper never called without a card id, got %d calls", kb.calls)
	}
	if resp.ProximaAcao == nil || resp.ProximaAcao.Tool != "kanban_next-step" {
		t.Fatalf("expected proxima_acao.tool=kanban_next-step, got %+v", resp.ProximaAcao)
	}
}

// TestConsult_Lifecycle_WithCardID_UsesRealNextStepAction covers the
// lifecycle path with an explicit CD- id present, wiring a real
// CardNextStepper whose Action overrides proxima_acao/racional.
func TestConsult_Lifecycle_WithCardID_UsesRealNextStepAction(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("kanban-lifecycle-guide#0", "kanban_next-step", "overview", "Guia do ciclo de vida de cards no kanban.", 0.70),
	}}
	kanbanFake := &fakeKanban{action: kanban.Action{
		ToStatus: kanban.StatusDoing, Description: "mover para doing", Tool: "kanban_card-move",
	}}
	svc := NewConsultService(oracle, nil, nil, nil, kanbanFake, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "card CD-777 nao move para doing"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kanbanFake.calls != 1 || kanbanFake.lastID != "CD-777" {
		t.Fatalf("expected CardNextStepper called once with CD-777, got calls=%d lastID=%q", kanbanFake.calls, kanbanFake.lastID)
	}
	if resp.Lifecycle == nil || resp.Lifecycle.CardID != "CD-777" || resp.Lifecycle.Action == nil {
		t.Fatalf("expected lifecycle match with resolved action, got %+v", resp.Lifecycle)
	}
	if resp.ProximaAcao == nil || resp.ProximaAcao.Tool != "kanban_card-move" {
		t.Fatalf("expected proxima_acao.tool taken from the resolved Action.Tool, got %+v", resp.ProximaAcao)
	}
	if resp.ProximaAcao.ExemploParams["card_id"] != "CD-777" {
		t.Fatalf("expected exemplo_params.card_id=CD-777, got %+v", resp.ProximaAcao.ExemploParams)
	}
	if !contains(resp.Fontes, "kanban:CD-777") {
		t.Fatalf("expected fontes to cite kanban:CD-777, got %v", resp.Fontes)
	}
}

// TestConsult_NotCovered_ReturnsHonestMissShapeAndRecordsMiss exercises the
// "sem cobertura" path (AC3): a low best-score returns exactly the honest
// {covered:false, misses_registrado:true, sugestao} shape and records the
// miss via the reused MissRecorder.
func TestConsult_NotCovered_ReturnsHonestMissShapeAndRecordsMiss(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("unrelated-guide#0", "unrelated-tool", "overview", "Nada a ver com a pergunta.", 0.2),
	}}
	writer := newFakeMissWriter()
	recorder := oraclemiss.NewMissRecorder(writer, 0)
	svc := NewConsultService(oracle, nil, nil, nil, nil, recorder, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "pergunta completamente desconhecida", WorkspaceID: "ws1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Covered || !resp.MissRegistrado || resp.Sugestao != "fallback humano" ||
		resp.ProximaAcao != nil || resp.Racional != "" || len(resp.ErrosComuns) != 0 ||
		len(resp.Alternativas) != 0 || len(resp.Fontes) != 0 || resp.Lifecycle != nil {
		t.Fatalf("expected honest miss shape {covered:false, misses_registrado:true, sugestao:\"fallback humano\"} with nothing else set, got %+v", resp)
	}

	select {
	case m := <-writer.saved:
		if m.Query != "pergunta completamente desconhecida" || m.WorkspaceID != "ws1" {
			t.Fatalf("expected miss recorded for the exact intent/workspace, got %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected MissRecorder to persist the miss, but SaveMiss was never called")
	}
}

// TestConsult_NotCovered_NilMissRecorderIsSafe ensures a ConsultService wired
// without any miss telemetry never panics and reports misses_registrado=false.
func TestConsult_NotCovered_NilMissRecorderIsSafe(t *testing.T) {
	oracle := &fakeOracle{results: nil}
	svc := NewConsultService(oracle, nil, nil, nil, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "qualquer coisa"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Covered || resp.MissRegistrado {
		t.Fatalf("expected covered=false, misses_registrado=false with no recorder wired, got %+v", resp)
	}
}

// TestConsult_OracleSearchError_Propagates ensures a hard retrieval failure
// is surfaced as an error, distinct from the honest "not covered" outcome.
func TestConsult_OracleSearchError_Propagates(t *testing.T) {
	oracle := &fakeOracle{err: context.DeadlineExceeded}
	svc := NewConsultService(oracle, nil, nil, nil, nil, nil, 0)

	if _, err := svc.Consult(context.Background(), ConsultRequest{Intent: "qualquer coisa"}); err == nil {
		t.Fatal("expected oracle search error to propagate")
	}
}

// TestConsult_Covered_EnrichesFromWorkspaceKBAndTips exercises AC1b: when a
// workspace_id is supplied, KB and tip matches are folded into
// alternativas/fontes.
func TestConsult_Covered_EnrichesFromWorkspaceKBAndTips(t *testing.T) {
	oracle := &fakeOracle{results: []domrag.Result{
		mkResult("guide#0", "some-tool", "overview", "Overview do some-tool.", 0.9),
	}}
	kbFake := &fakeKB{entries: []kb.KBEntry{{ID: "kb-1", Problem: "Problema recorrente X"}}}
	tipFake := &fakeTip{tips: []tip.Tip{{ID: "tip-1", Content: "Dica operacional Y"}}}
	svc := NewConsultService(oracle, kbFake, tipFake, nil, nil, nil, 0)

	resp, err := svc.Consult(context.Background(), ConsultRequest{Intent: "algo", WorkspaceID: "ws1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !contains(resp.Alternativas, "kb:kb-1") {
		t.Fatalf("expected alternativas to include kb match, got %v", resp.Alternativas)
	}
	if !contains(resp.Alternativas, "tip:tip-1") {
		t.Fatalf("expected alternativas to include tip match, got %v", resp.Alternativas)
	}
	if !contains(resp.Fontes, "kb:kb-1") || !contains(resp.Fontes, "tip:tip-1") {
		t.Fatalf("expected fontes to include kb/tip ids, got %v", resp.Fontes)
	}
}

