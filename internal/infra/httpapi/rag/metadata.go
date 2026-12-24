package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// RAGMetadataHandlers dispatches POST /tools/rag.metadata-search.
type RAGMetadataHandlers struct{ svc RAGService }

// NewRAGMetadataHandlers constructs the handler.
func NewRAGMetadataHandlers(svc RAGService) *RAGMetadataHandlers {
	return &RAGMetadataHandlers{svc: svc}
}

// Register attaches the endpoint to mux.
func (h *RAGMetadataHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.metadata-search", h.handleMetadataSearch)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragMetadataSearchReq struct {
	Query   string            `json:"query"`
	K       int               `json:"k"`
	Filters map[string]string `json:"filters"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *RAGMetadataHandlers) handleMetadataSearch(w http.ResponseWriter, r *http.Request) {
	var req ragMetadataSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	k := req.K
	if k <= 0 {
		k = 10
	}

	results, err := h.svc.Search(r.Context(), req.Query, k)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}

	filtered := filterByMetadata(results, req.Filters)
	if filtered == nil {
		filtered = []domrag.Result{}
	}
	httputil.WriteJSON(w, http.StatusOK, ragSearchResp{Results: filtered})
}

// filterByMetadata returns only results where every filter key-value pair is
// present in the chunk metadata. Empty filters returns all results unchanged.
func filterByMetadata(results []domrag.Result, filters map[string]string) []domrag.Result {
	if len(filters) == 0 {
		return results
	}
	out := make([]domrag.Result, 0, len(results))
	for _, r := range results {
		if matchesAll(r.Chunk.Metadata, filters) {
			out = append(out, r)
		}
	}
	return out
}

// widenPoolForFilter returns a candidate pool size larger than k so that,
// after a metadata post-filter narrows the result set, there is still a
// realistic chance of returning up to k matches. Used by any handler that
// applies filterByMetadata on top of a vector search — same pool-then-filter
// shape as SearchContract's contractID narrowing (service_contract.go).
//
// Known limitation (same class already accepted for SearchContract/vault
// enrichment): if more than pool candidates share the workspace×namespace
// partition and fewer than k of the FIRST pool candidates match the filter,
// matching candidates beyond pool are not found. A true fix requires pushing
// the filter into SQL (WHERE metadata @> ...), which would mean adding a new
// method to the vector.VectorStore port — implemented by every store fake in
// internal/app/rag, internal/app/domainmap, and internal/infra/postgres test
// suites. That blast radius is out of scope for a metadata-filter addition;
// tracked as a follow-up if k-undercounting is observed in practice.
func widenPoolForFilter(k int) int {
	pool := k * 10
	if pool < 50 {
		pool = 50
	}
	return pool
}

func matchesAll(meta, filters map[string]string) bool {
	for k, v := range filters {
		if meta[k] != v {
			return false
		}
	}
	return true
}
