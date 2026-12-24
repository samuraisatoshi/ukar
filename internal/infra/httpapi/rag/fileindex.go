package raghttp

import (
	"context"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// RAGFileIndexHandlers dispatches POST /tools/rag.file-index.
// Indexes a single file into namespace=files using the line-window chunker.
type RAGFileIndexHandlers struct{ svc RAGFileIndexService }

// RAGFileIndexService is the minimal port for file indexing.
type RAGFileIndexService interface {
	IndexFiles(ctx context.Context, workspaceID, filePath string) error
}

// NewRAGFileIndexHandlers constructs the handler.
func NewRAGFileIndexHandlers(svc RAGFileIndexService) *RAGFileIndexHandlers {
	return &RAGFileIndexHandlers{svc: svc}
}

// Register attaches the endpoint to mux.
func (h *RAGFileIndexHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.file-index", h.handle)
}

type ragFileIndexReq struct {
	Path        string `json:"path"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *RAGFileIndexHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req ragFileIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.Path, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = effectiveWS(r)
	}

	if err := h.svc.IndexFiles(r.Context(), req.WorkspaceID, req.Path); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "indexed", "path": req.Path})
}
