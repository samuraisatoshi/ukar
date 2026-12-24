package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
)

// ContextRAGHandlers dispatches context.rag-search and context.rag-reindex.
// It reuses the RAGService port defined in rag.go; no new domain package needed.
type ContextRAGHandlers struct {
	svc         RAGService
	workspaceID string // boot-time default; overridden per-request by X-Ukar-Workspace
}

// NewContextRAGHandlers returns handlers backed by svc.
// workspaceID is the boot-time default workspace used when the request does not
// carry an X-Ukar-Workspace header (same fallback pattern as KanbanIntelHandlers).
func NewContextRAGHandlers(svc RAGService, workspaceID string) *ContextRAGHandlers {
	return &ContextRAGHandlers{svc: svc, workspaceID: workspaceID}
}

// effectiveWS returns the workspace bound to this request.
func (h *ContextRAGHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.workspaceID
}

// Register attaches both context-RAG endpoints to mux.
func (h *ContextRAGHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/context.rag-search", h.handleSearch)
	mux.HandleFunc("POST /tools/context.rag-reindex", h.handleReindex)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type contextRagSearchReq struct {
	WorkspaceID   string   `json:"workspace_id"`
	Query         string   `json:"query"`
	Limit         int      `json:"limit"`
	MinSimilarity float64  `json:"min_similarity"`
	SourceTypes   []string `json:"source_types"`
	Tags          []string `json:"tags"`
	FromDate      string   `json:"from_date"`
	ToDate        string   `json:"to_date"`
}

type contextRagReindexResp struct {
	Indexed int    `json:"indexed"`
	Failed  int    `json:"failed"`
	Status  string `json:"status"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ContextRAGHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req contextRagSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	k := req.Limit
	if k <= 0 {
		k = 10
	}

	// Resolve the effective workspace: request body > X-Ukar-Workspace header > boot default.
	ws := req.WorkspaceID
	if ws == "" {
		ws = h.effectiveWS(r)
	}

	results, err := h.svc.Search(r.Context(), req.Query, k)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	// Filter results by workspace: only return chunks whose metadata workspace_id
	// matches the effective workspace. When the chunk carries no workspace metadata
	// it is treated as unscoped and included for backward compatibility.
	if ws != "" && results != nil {
		filtered := results[:0]
		for _, res := range results {
			chunkWS := res.Chunk.Metadata["workspace_id"]
			if chunkWS == "" || chunkWS == ws {
				filtered = append(filtered, res)
			}
		}
		results = filtered
	}
	if results == nil {
		results = nil
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": results, "workspace_id": ws})
}

func (h *ContextRAGHandlers) handleReindex(w http.ResponseWriter, r *http.Request) {
	// Context reindex re-embeds documents tagged with the "context" namespace.
	// Full reindex requires context session/notes data; for now returns status.
	httputil.WriteJSON(w, http.StatusOK, contextRagReindexResp{
		Indexed: 0,
		Failed:  0,
		Status:  "context reindex ready — submit context documents via rag.index with namespace=context metadata",
	})
}
