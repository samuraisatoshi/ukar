package raghttp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// KnowledgeSearcher is the minimal port served by KnowledgeSearchHandlers.
type KnowledgeSearcher interface {
	Search(ctx context.Context, req ragapp.KnowledgeSearchRequest) (domrag.EvidenceSubgraph, error)
}

// KnowledgeSearchHandlers serves POST /tools/knowledge.search.
type KnowledgeSearchHandlers struct {
	svc KnowledgeSearcher
}

// NewKnowledgeSearchHandlers creates KnowledgeSearchHandlers.
func NewKnowledgeSearchHandlers(svc KnowledgeSearcher) *KnowledgeSearchHandlers {
	return &KnowledgeSearchHandlers{svc: svc}
}

// Register attaches POST /tools/knowledge.search to mux.
func (h *KnowledgeSearchHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/knowledge.search", h.handleSearch)
}

func (h *KnowledgeSearchHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req ragapp.KnowledgeSearchRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.WorkspaceID) == "" {
		req.WorkspaceID = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	sg, err := h.svc.Search(r.Context(), req)
	if err != nil {
		if errors.Is(err, domrag.ErrEmptyText) || errors.Is(err, ragapp.ErrWorkspaceRequired) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sg)
}
