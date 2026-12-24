package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// RagContractHandlers dispatches rag.contract-index and rag.contract-search
// (EP-CONTRACT-GOV F1) — a namespace dedicated to canonical contract
// documents, scoped per owner_workspace_id (unlike oracle, which is global).
// Reuses the RAGService port defined in rag.go.
type RagContractHandlers struct {
	svc RAGService
}

// NewRagContractHandlers returns handlers backed by svc.
func NewRagContractHandlers(svc RAGService) *RagContractHandlers {
	return &RagContractHandlers{svc: svc}
}

// Register attaches both contract RAG endpoints to mux.
func (h *RagContractHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.contract-search", h.handleSearch)
	mux.HandleFunc("POST /tools/rag.contract-index", h.handleIndex)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragContractSearchReq struct {
	OwnerWorkspaceID string `json:"owner_workspace_id"`
	Query            string `json:"query"`
	TopK             int    `json:"top_k"`
	ContractID       string `json:"contract_id"`
}

type ragContractIndexReq struct {
	OwnerWorkspaceID string            `json:"owner_workspace_id"`
	Documents        []domrag.Document `json:"documents"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *RagContractHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req ragContractSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.OwnerWorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "owner_workspace_id is required")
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

	results, err := h.svc.SearchContract(r.Context(), req.OwnerWorkspaceID, req.Query, k, req.ContractID)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	if results == nil {
		results = []domrag.Result{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (h *RagContractHandlers) handleIndex(w http.ResponseWriter, r *http.Request) {
	var req ragContractIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.OwnerWorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "owner_workspace_id is required")
		return
	}
	if len(req.Documents) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "documents must not be empty")
		return
	}

	if err := h.svc.IndexContract(r.Context(), req.OwnerWorkspaceID, req.Documents...); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"indexed": len(req.Documents)})
}
