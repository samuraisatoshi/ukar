package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// RAGSearchSvc is the minimal port consumed by DomainMapRAGSearchHandlers.
type RAGSearchSvc interface {
	Search(ctx context.Context, workspaceID, query string, k int) ([]domainmap.DomainMapSearchResult, error)
}

// DomainMapRAGSearchHandlers exposes POST /tools/domainmap/rag-search.
type DomainMapRAGSearchHandlers struct{ svc RAGSearchSvc }

// NewDomainMapRAGSearchHandlers constructs DomainMapRAGSearchHandlers.
func NewDomainMapRAGSearchHandlers(svc RAGSearchSvc) *DomainMapRAGSearchHandlers {
	return &DomainMapRAGSearchHandlers{svc: svc}
}

// Register attaches the rag-search endpoint to mux.
func (h *DomainMapRAGSearchHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.rag-search", h.handleRAGSearch)
}

type dmRAGSearchReq struct {
	WorkspaceID string `json:"workspace_id"`
	Query       string `json:"query"`
	K           int    `json:"k"`
	wire.Opts
}

type dmRAGSearchResp struct {
	WorkspaceID string                            `json:"workspace_id"`
	Query       string                            `json:"query"`
	Results     []domainmap.DomainMapSearchResult `json:"results"`
}

func (h *DomainMapRAGSearchHandlers) handleRAGSearch(w http.ResponseWriter, r *http.Request) {
	var req dmRAGSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	k := req.K
	if f != wire.FormatFull {
		k = briefK(req.K)
	}

	results, err := h.svc.Search(r.Context(), req.WorkspaceID, req.Query, k)
	if err != nil {
		switch {
		case errors.Is(err, domainmap.ErrEmptyQuery):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, domainmap.ErrQueryInjection):
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, dmSearchBrief(results, req.Opts), req.Fields)
		return
	}
	if results == nil {
		results = []domainmap.DomainMapSearchResult{}
	}
	httputil.WriteJSON(w, http.StatusOK, dmRAGSearchResp{
		WorkspaceID: req.WorkspaceID,
		Query:       req.Query,
		Results:     results,
	})
}
