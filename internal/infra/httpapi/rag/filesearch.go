package raghttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// RAGFileSearchHandlers dispatches POST /tools/rag.file-search.
type RAGFileSearchHandlers struct{ svc RAGService }

// NewRAGFileSearchHandlers constructs the handler.
func NewRAGFileSearchHandlers(svc RAGService) *RAGFileSearchHandlers {
	return &RAGFileSearchHandlers{svc: svc}
}

// Register attaches the endpoint to mux.
func (h *RAGFileSearchHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.file-search", h.handle)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragFileSearchReq struct {
	Path        string `json:"path"`
	Query       string `json:"query"`
	WorkspaceID string `json:"workspace_id"`
	K           int    `json:"k"`
}

type ragFileSearchResp struct {
	Chunks    interface{} `json:"chunks"`
	Stale     bool        `json:"stale"`
	IndexedAt *time.Time  `json:"indexed_at,omitempty"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *RAGFileSearchHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req ragFileSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = effectiveWS(r)
	}
	k := req.K
	if k <= 0 {
		k = 10
	}

	results, indexedAt, stale, err := h.svc.SearchByFile(r.Context(), req.WorkspaceID, req.Path, req.Query, k)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	if results == nil {
		results = nil
	}

	resp := ragFileSearchResp{
		Chunks: results,
		Stale:  stale,
	}
	if !indexedAt.IsZero() {
		resp.IndexedAt = &indexedAt
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
