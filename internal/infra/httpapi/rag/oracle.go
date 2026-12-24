package raghttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// RagOracleHandlers dispatches rag.oracle-search and rag.oracle-index.
// Oracle is a separate namespace for governance and pattern documentation.
// Reuses the RAGService port defined in rag.go.
type RagOracleHandlers struct {
	svc          RAGService
	missRecorder *oraclemiss.MissRecorder // optional (CD-ORACLE-MISS-TELEMETRY)
}

// NewRagOracleHandlers returns handlers backed by svc.
func NewRagOracleHandlers(svc RAGService) *RagOracleHandlers {
	return &RagOracleHandlers{svc: svc}
}

// SetMissRecorder wires the oracle-search miss recorder (CD-ORACLE-MISS-TELEMETRY).
// Optional — a handler without one simply skips miss telemetry.
func (h *RagOracleHandlers) SetMissRecorder(r *oraclemiss.MissRecorder) {
	h.missRecorder = r
}

// Register attaches both oracle RAG endpoints to mux.
func (h *RagOracleHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.oracle-search", h.handleSearch)
	mux.HandleFunc("POST /tools/rag.oracle-index", h.handleIndex)
	mux.HandleFunc("POST /tools/oracle.search-tools", h.handleSearchTools)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragOracleSearchReq struct {
	Query       string `json:"query"`
	TopK        int    `json:"top_k"`
	Domain      string `json:"domain"`
	WorkspaceID string `json:"workspace_id,omitempty"` // best-effort, for miss telemetry only
	wire.Opts
}

type ragOracleIndexReq struct {
	Documents []domrag.Document `json:"documents"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *RagOracleHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req ragOracleSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	k := req.TopK
	if k <= 0 {
		k = 5
	}
	if f != wire.FormatFull {
		k = briefK(req.TopK)
	}

	results, err := h.svc.SearchOracle(r.Context(), req.Query, k)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}

	var bestScore float64
	if len(results) > 0 {
		bestScore = float64(results[0].Score)
	}
	h.missRecorder.RecordIfMiss(req.Query, bestScore, len(results) > 0, req.WorkspaceID)

	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, oracleBrief(results, req.Opts), req.Fields)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"results":   results,
		"synthesis": synthesizeOracleResults(results),
	})
}

// oracleSynthesis groups ranked oracle chunks into the canonical structure
// oracle guides already encode via chunk_type (CD-ORACLE-SEARCH-SYNTHESIS):
// overview -> OQueEParaQueServe, parameters+example -> ComoUsar,
// errors+antipatterns -> BoasPraticas. Deterministic — a reorganisation of
// results already returned by SearchOracle's ranking, not a new retrieval or
// an LLM pass. A chunk whose chunk_type is unset or unrecognised (guides
// indexed before CD-650's canonical schema) falls into Outros so nothing is
// silently dropped. Each bucket preserves the score-descending order of
// results — grouping never re-ranks.
type oracleSynthesis struct {
	OQueEParaQueServe []domrag.Result `json:"o_que_e_para_que_serve,omitempty"`
	ComoUsar          []domrag.Result `json:"como_usar,omitempty"`
	BoasPraticas      []domrag.Result `json:"boas_praticas,omitempty"`
	Outros            []domrag.Result `json:"outros,omitempty"`
}

func synthesizeOracleResults(results []domrag.Result) oracleSynthesis {
	var s oracleSynthesis
	for _, r := range results {
		switch r.Chunk.Metadata["chunk_type"] {
		case "overview":
			s.OQueEParaQueServe = append(s.OQueEParaQueServe, r)
		case "parameters", "example":
			s.ComoUsar = append(s.ComoUsar, r)
		case "errors", "antipatterns":
			s.BoasPraticas = append(s.BoasPraticas, r)
		default:
			s.Outros = append(s.Outros, r)
		}
	}
	return s
}

func (h *RagOracleHandlers) handleIndex(w http.ResponseWriter, r *http.Request) {
	var req ragOracleIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.Documents) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "documents must not be empty")
		return
	}

	// Tag each document with oracle namespace metadata.
	docs := make([]domrag.Document, len(req.Documents))
	for i, d := range req.Documents {
		meta := make(map[string]string, len(d.Metadata)+1)
		for k, v := range d.Metadata {
			meta[k] = v
		}
		meta["namespace"] = "oracle"
		docs[i] = domrag.Document{ID: d.ID, Source: d.Source, Text: d.Text, Metadata: meta}
	}

	if err := h.svc.IndexOracle(r.Context(), docs...); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"indexed": len(docs)})
}
