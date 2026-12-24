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

// ContextPackAssembler is the minimal port served by ContextPackHandlers.
type ContextPackAssembler interface {
	Assemble(ctx context.Context, req domrag.ContextPackRequest) (domrag.ContextPack, error)
}

// ContextPackHandlers serves POST /tools/context.pack.
type ContextPackHandlers struct {
	svc ContextPackAssembler
}

// NewContextPackHandlers creates ContextPackHandlers.
func NewContextPackHandlers(svc ContextPackAssembler) *ContextPackHandlers {
	return &ContextPackHandlers{svc: svc}
}

// Register attaches POST /tools/context.pack to mux.
func (h *ContextPackHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/context.pack", h.handlePack)
}

func (h *ContextPackHandlers) handlePack(w http.ResponseWriter, r *http.Request) {
	var req domrag.ContextPackRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.WorkspaceID) == "" {
		req.WorkspaceID = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	pack, err := h.svc.Assemble(r.Context(), req)
	if err != nil {
		if errors.Is(err, ragapp.ErrWorkspaceRequired) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, pack)
}
