package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ---------------------------------------------------------------------------
// RAGService interface — allows tests to inject fakes without importing ragapp.
// The compile-time assertion that *ragapp.Service satisfies this interface
// lives in rag_test.go to avoid importing the app layer from this file.
// ---------------------------------------------------------------------------

// RAGService is the minimal port required by RAGHandlers. Both methods mirror
// the signatures on ragapp.Service so the concrete service satisfies it
// without an adapter.
type RAGService interface {
	// Index chunks, embeds, and stores the given documents.
	Index(ctx context.Context, docs ...domrag.Document) error

	// IndexChunks embeds and stores pre-built chunks with optional topological metadata.
	IndexChunks(ctx context.Context, chunks ...domrag.Chunk) error

	// Search embeds query and returns the top-k closest chunks.
	Search(ctx context.Context, query string, k int) ([]domrag.Result, error)

	// SearchOracle embeds query and returns top-k chunks from the oracle namespace only.
	SearchOracle(ctx context.Context, query string, k int) ([]domrag.Result, error)

	// IndexOracle stores docs in the global oracle namespace (workspace_id="", namespace="oracle").
	IndexOracle(ctx context.Context, docs ...domrag.Document) error

	// IndexVault stores docs in the vault namespace of workspaceID.
	IndexVault(ctx context.Context, workspaceID string, docs ...domrag.Document) error

	// SearchVault returns top-k chunks from the vault namespace of workspaceID.
	SearchVault(ctx context.Context, workspaceID, query string, k int) ([]domrag.Result, error)

	// SearchByFile returns chunks from the given file path most similar to query,
	// along with freshness info (IndexedAt, Stale).
	SearchByFile(ctx context.Context, workspaceID, path, query string, k int) (results []domrag.Result, indexedAt time.Time, stale bool, err error)

	// IndexContract stores docs in the "contracts" namespace of ownerWorkspaceID
	// (EP-CONTRACT-GOV F1).
	IndexContract(ctx context.Context, ownerWorkspaceID string, docs ...domrag.Document) error

	// SearchContract returns top-k chunks from the "contracts" namespace of
	// ownerWorkspaceID, optionally narrowed to a single contractID.
	SearchContract(ctx context.Context, ownerWorkspaceID, query string, k int, contractID string) ([]domrag.Result, error)
}

// ---------------------------------------------------------------------------
// RAGHandlers — thin JSON dispatch over POST /tools/rag.*
// ---------------------------------------------------------------------------

// RAGHandlers bundles the two RAG HTTP handlers (rag.index, rag.search).
// No business logic lives here; each handler decodes JSON, calls the injected
// RAGService, encodes the result, and maps errors to HTTP status codes.
type RAGHandlers struct {
	svc RAGService
}

// NewRAGHandlers constructs RAGHandlers backed by svc. svc must be non-nil.
func NewRAGHandlers(svc RAGService) *RAGHandlers {
	return &RAGHandlers{svc: svc}
}

// Register attaches the two RAG tool endpoints to mux.
func (h *RAGHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.index", h.handleIndex)
	mux.HandleFunc("POST /tools/rag.search", h.handleSearch)
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

// ragChunkInput is a pre-built chunk with optional topological enrichment.
// Used when the caller (e.g. domainmap_analyze) provides chunks directly.
type ragChunkInput struct {
	ID             string            `json:"id"`
	DocID          string            `json:"doc_id"`
	Index          int               `json:"index"`
	Text           string            `json:"text"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	EntityFQN      string            `json:"entity_fqn,omitempty"`
	Kind           string            `json:"kind,omitempty"`
	BoundedContext string            `json:"bounded_context,omitempty"`
	Calls          []string          `json:"calls,omitempty"`
	CalledBy       []string          `json:"called_by,omitempty"`
}

type ragIndexReq struct {
	Documents     []domrag.Document `json:"documents"`
	WorkspaceRoot string            `json:"workspace_root"`
	Chunks        []ragChunkInput   `json:"chunks,omitempty"`
}

type ragIndexResp struct {
	Indexed int `json:"indexed"`
	Skipped int `json:"skipped,omitempty"`
	Errors  int `json:"errors,omitempty"`
}

type ragSearchReq struct {
	Query string `json:"query"`
	K     int    `json:"k"`
	// DocClass optionally narrows results to a single doc_class value (the
	// vault taxonomy: scope-doc, kb, architecture, deploy, formal-spec,
	// reference, note — CD-VAULT-CHUNKER-DOCCLASS). Only vault-namespace
	// chunks carry doc_class; code-namespace chunks never match a non-empty
	// filter. Omitted/empty = no filter, identical to pre-existing behavior.
	DocClass string `json:"doc_class,omitempty"`
}

type ragSearchResp struct {
	Results []domrag.Result `json:"results"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleIndex decodes a list of documents from the JSON body and calls
// RAGService.Index. Returns 200 with the count of documents submitted.
// Returns 400 on malformed JSON or missing query; 500 on service errors.
func (h *RAGHandlers) handleIndex(w http.ResponseWriter, r *http.Request) {
	var req ragIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// Workspace mode: discover files via filesystem walk.
	if req.WorkspaceRoot != "" {
		docs, skipped, errCount := walkWorkspace(req.WorkspaceRoot, globalFileIndex)
		if len(docs) > 0 {
			if err := h.svc.Index(r.Context(), docs...); err != nil {
				httputil.WriteError(w, ragErr(err), err.Error())
				return
			}
		}
		httputil.WriteJSON(w, http.StatusOK, ragIndexResp{Indexed: len(docs), Skipped: skipped, Errors: errCount})
		return
	}

	// Chunk-list mode: pre-built chunks with topological metadata.
	if len(req.Chunks) > 0 {
		chunks := make([]domrag.Chunk, 0, len(req.Chunks))
		for _, c := range req.Chunks {
			if c.ID == "" || c.Text == "" {
				httputil.WriteError(w, http.StatusBadRequest, "each chunk requires id and text")
				return
			}
			chunks = append(chunks, domrag.Chunk{
				ID:             c.ID,
				DocID:          c.DocID,
				Index:          c.Index,
				Text:           c.Text,
				Metadata:       c.Metadata,
				EntityFQN:      c.EntityFQN,
				Kind:           c.Kind,
				BoundedContext: c.BoundedContext,
				Calls:          c.Calls,
				CalledBy:       c.CalledBy,
			})
		}
		if err := h.svc.IndexChunks(r.Context(), chunks...); err != nil {
			httputil.WriteError(w, ragErr(err), err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, ragIndexResp{Indexed: len(chunks)})
		return
	}

	// Document-list mode (original behaviour).
	if len(req.Documents) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "documents must not be empty")
		return
	}
	if err := h.svc.Index(r.Context(), req.Documents...); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, ragIndexResp{Indexed: len(req.Documents)})
}

// handleSearch decodes a query string and k from the JSON body, calls
// RAGService.Search, and returns the results as a JSON array.
// Returns 400 on malformed JSON or empty query; 500 on service errors.
//
// When req.DocClass is set, the candidate pool is widened (widenPoolForFilter)
// before calling Search, results are narrowed with filterByMetadata, then
// truncated back to k — so k counts already-filtered results (CT-CHUNKER-2).
// Omitting doc_class is byte-for-byte the pre-existing behavior.
func (h *RAGHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req ragSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query must not be empty")
		return
	}
	k := req.K
	if k <= 0 {
		k = 10 // sensible default
	}

	searchK := k
	if req.DocClass != "" {
		searchK = widenPoolForFilter(k)
	}
	results, err := h.svc.Search(r.Context(), req.Query, searchK)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	if req.DocClass != "" {
		results = filterByMetadata(results, map[string]string{"doc_class": req.DocClass})
		if len(results) > k {
			results = results[:k]
		}
	}
	if results == nil {
		results = []domrag.Result{}
	}
	httputil.WriteJSON(w, http.StatusOK, ragSearchResp{Results: results})
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// ragErr maps well-known RAG domain sentinel errors to HTTP status codes.
// Unknown errors map to 500.
func ragErr(err error) int {
	switch {
	case errors.Is(err, domrag.ErrEmptyText):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
