package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// RagLifecycleHandlers dispatches rag.delete, rag.update, rag.status.
// It reuses the RAGService port from rag.go. Delete is not yet supported by
// the pgvector VectorStore (Upsert-only); the endpoint returns an honest
// status. Update is implemented as re-index (Upsert is idempotent by doc ID).
type RagLifecycleHandlers struct {
	svc RAGService
}

// NewRagLifecycleHandlers returns handlers backed by svc.
func NewRagLifecycleHandlers(svc RAGService) *RagLifecycleHandlers {
	return &RagLifecycleHandlers{svc: svc}
}

// Register attaches the three RAG lifecycle endpoints to mux.
func (h *RagLifecycleHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.delete", h.handleDelete)
	mux.HandleFunc("POST /tools/rag.update", h.handleUpdate)
	mux.HandleFunc("POST /tools/rag.status", h.handleStatus)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragDeleteReq struct {
	DocID     string `json:"doc_id"`
	Namespace string `json:"namespace"`
}

type ragDeleteResp struct {
	Deleted bool   `json:"deleted"`
	DocID   string `json:"doc_id"`
	Note    string `json:"note,omitempty"`
}

type ragUpdateReq struct {
	Document domrag.Document `json:"document"`
}

type ragUpdateResp struct {
	Updated bool   `json:"updated"`
	DocID   string `json:"doc_id"`
}

type ragStatusResp struct {
	StoreType string `json:"store_type"`
	Status    string `json:"status"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *RagLifecycleHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req ragDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.DocID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "doc_id is required")
		return
	}
	// The pgvector VectorStore adapter exposes Upsert+Search only; bulk delete
	// by doc_id is not yet available. Callers should re-index their corpus
	// without the target document to achieve removal.
	httputil.WriteJSON(w, http.StatusOK, ragDeleteResp{
		Deleted: false,
		DocID:   req.DocID,
		Note:    "delete not yet supported by pgvector adapter; re-index corpus without the document to remove it",
	})
}

func (h *RagLifecycleHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req ragUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Document.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "document.id is required")
		return
	}
	// Update = re-index; Upsert is idempotent by ID so existing chunks are replaced.
	if err := h.svc.Index(r.Context(), req.Document); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, ragUpdateResp{Updated: true, DocID: req.Document.ID})
}

func (h *RagLifecycleHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, ragStatusResp{
		StoreType: "pgvector",
		Status:    "ok",
	})
}
