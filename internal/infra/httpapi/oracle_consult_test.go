package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/oracleconsult"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// fakeOracleConsultOracle implements oracleconsult.OracleSearcher for the
// oracle.consult HTTP e2e tests (CT-CONSULT-3).
type fakeOracleConsultOracle struct {
	results []domrag.Result
}

func (f *fakeOracleConsultOracle) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return f.results, nil
}

// mkOracleResult builds a domrag.Result carrying the tool_name/chunk_type
// metadata the real OracleChunker stamps on every indexed guide chunk, so
// these HTTP-level fixtures exercise the exact extraction path production
// code relies on (mirrors oracleconsult's own internal mkResult test
// helper, unexported across the package boundary).
func mkOracleResult(docID, toolName, chunkType, text string, score float32) domrag.Result {
	return domrag.Result{
		Chunk: domrag.Chunk{
			ID:    docID + "#" + chunkType,
			DocID: docID,
			Text:  text,
			Metadata: map[string]string{
				"tool_name":  toolName,
				"chunk_type": chunkType,
			},
		},
		Score: score,
	}
}

func oracleConsultServer(t *testing.T, svc *oracleconsult.ConsultService) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewOracleConsultHandlers(svc).Register(mux)
	return httptest.NewServer(mux)
}

func postOracleConsult(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/tools/oracle.consult", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("post oracle.consult: %v", err)
	}
	return resp
}

type oracleConsultOut struct {
	Covered        bool   `json:"covered"`
	MissRegistrado bool   `json:"misses_registrado"`
	Sugestao       string `json:"sugestao"`
	ProximaAcao    *struct {
		Tool string `json:"tool"`
	} `json:"proxima_acao"`
	Fontes    []string `json:"fontes"`
	Lifecycle *struct {
		Matched bool   `json:"matched"`
		CardID  string `json:"card_id"`
	} `json:"lifecycle"`
}

// TestOracleConsult_VaultReindexIntent_Covered is fixture 1 from CT-CONSULT-3:
// intent "como acompanhar o reindex do vault" must return, end-to-end through
// the real /tools/oracle.consult HTTP handler, a covered briefing citing
// rag_vault-reindex-status.
func TestOracleConsult_VaultReindexIntent_Covered(t *testing.T) {
	oracle := &fakeOracleConsultOracle{results: []domrag.Result{
		mkOracleResult("vault-reindex-guide", "rag_vault-reindex-status", "overview", "Explica como acompanhar o status do reindex do vault.", 0.91),
		mkOracleResult("vault-reindex-guide", "rag_vault-reindex-status", "example", `rag_vault-reindex-status workspace_id="ws1"`, 0.80),
	}}
	svc := oracleconsult.NewConsultService(oracle, nil, nil, nil, nil, nil, 0)
	srv := oracleConsultServer(t, svc)
	defer srv.Close()

	resp := postOracleConsult(t, srv, `{"intent":"como acompanhar o reindex do vault"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out oracleConsultOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Covered {
		t.Fatalf("expected covered=true, got %+v", out)
	}
	if out.ProximaAcao == nil || out.ProximaAcao.Tool != "rag_vault-reindex-status" {
		t.Fatalf("expected proxima_acao.tool=rag_vault-reindex-status, got %+v", out.ProximaAcao)
	}
	found := false
	for _, f := range out.Fontes {
		if strings.Contains(f, "vault-reindex-guide") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected fontes to cite vault-reindex-guide, got %v", out.Fontes)
	}
}

// TestOracleConsult_CardLifecycleIntent_MatchesLifecycle is fixture 2 from
// CT-CONSULT-3: intent "meu card não move para doing" (no CD-/EP- id present)
// must still take the lifecycle branch end-to-end through the real handler.
func TestOracleConsult_CardLifecycleIntent_MatchesLifecycle(t *testing.T) {
	oracle := &fakeOracleConsultOracle{results: []domrag.Result{
		mkOracleResult("kanban-lifecycle-guide", "kanban_next-step", "overview", "Guia do ciclo de vida de cards no kanban.", 0.70),
	}}
	svc := oracleconsult.NewConsultService(oracle, nil, nil, nil, nil, nil, 0)
	srv := oracleConsultServer(t, svc)
	defer srv.Close()

	resp := postOracleConsult(t, srv, `{"intent":"meu card não move para doing"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out oracleConsultOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Lifecycle == nil || !out.Lifecycle.Matched {
		t.Fatalf("expected lifecycle.matched=true, got %+v", out.Lifecycle)
	}
	if out.Lifecycle.CardID != "" {
		t.Fatalf("expected no card id extracted, got %q", out.Lifecycle.CardID)
	}
	if out.ProximaAcao == nil || out.ProximaAcao.Tool != "kanban_next-step" {
		t.Fatalf("expected proxima_acao.tool=kanban_next-step, got %+v", out.ProximaAcao)
	}
}

// TestOracleConsult_UnknownIntent_NotCovered is fixture 3 from CT-CONSULT-3:
// an intent with no real oracle match returns the honest not-covered shape
// end-to-end through the real handler.
func TestOracleConsult_UnknownIntent_NotCovered(t *testing.T) {
	oracle := &fakeOracleConsultOracle{}
	svc := oracleconsult.NewConsultService(oracle, nil, nil, nil, nil, nil, 0)
	srv := oracleConsultServer(t, svc)
	defer srv.Close()

	resp := postOracleConsult(t, srv, `{"intent":"pergunta completamente aleatoria sem nenhuma relacao com o ukar"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out oracleConsultOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Covered {
		t.Fatalf("expected covered=false, got %+v", out)
	}
}

// TestOracleConsult_MissingIntent_BadRequest ensures the handler validates
// the request the same way every other handler in this package does.
func TestOracleConsult_MissingIntent_BadRequest(t *testing.T) {
	svc := oracleconsult.NewConsultService(&fakeOracleConsultOracle{}, nil, nil, nil, nil, nil, 0)
	srv := oracleConsultServer(t, svc)
	defer srv.Close()

	resp := postOracleConsult(t, srv, `{"intent":""}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", resp.StatusCode)
	}
}
