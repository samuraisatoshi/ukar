package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// RAGService is the minimal interface needed by ToolAdvisorHandlers.
type RAGService interface {
	Search(ctx context.Context, query string, k int) ([]domrag.Result, error)
}

func ragErr(err error) int {
	switch {
	case errors.Is(err, domrag.ErrEmptyText):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// ToolAdvisorHandlers dispatches POST /tools/tool-advisor.
// Uses the Oracle RAG index to route an intent to the best matching tools,
// with a 24h in-memory cache keyed by (intent, workspace_id).
type ToolAdvisorHandlers struct {
	svc   RAGService
	cache sync.Map // key: string → toolAdvisorCacheEntry
}

type toolAdvisorCacheEntry struct {
	resp      toolAdvisorResp
	storedAt  time.Time
}

// NewToolAdvisorHandlers constructs ToolAdvisorHandlers backed by svc.
func NewToolAdvisorHandlers(svc RAGService) *ToolAdvisorHandlers {
	return &ToolAdvisorHandlers{svc: svc}
}

// Register attaches the tool-advisor endpoint to mux.
func (h *ToolAdvisorHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/tool-advisor", h.handleAdvise)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type toolAdvisorReq struct {
	Intent      string `json:"intent"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	TopK        int    `json:"top_k,omitempty"`
}

type toolMatch struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Score       float64 `json:"score"`
}

type toolAdvisorResp struct {
	Tools    []toolMatch `json:"tools"`
	CacheHit bool        `json:"cache_hit"`
}

// ── Handler ───────────────────────────────────────────────────────────────────

func (h *ToolAdvisorHandlers) handleAdvise(w http.ResponseWriter, r *http.Request) {
	var req toolAdvisorReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Intent) == "" {
		writeError(w, http.StatusBadRequest, "intent is required")
		return
	}

	k := req.TopK
	if k <= 0 {
		k = 8
	}

	cacheKey := req.Intent + "|" + req.WorkspaceID
	if cached, ok := h.cache.Load(cacheKey); ok {
		entry := cached.(toolAdvisorCacheEntry)
		if time.Since(entry.storedAt) <= 24*time.Hour {
			resp := entry.resp
			resp.CacheHit = true
			writeJSON(w, http.StatusOK, resp)
			return
		}
		h.cache.Delete(cacheKey)
	}

	results, err := h.svc.Search(r.Context(), req.Intent, k)
	if err != nil {
		writeError(w, ragErr(err), err.Error())
		return
	}

	tools := make([]toolMatch, 0, len(results))
	for _, res := range results {
		name := res.Chunk.Metadata["tool_name"]
		if name == "" {
			name = res.Chunk.Metadata["source"]
		}
		tools = append(tools, toolMatch{
			Name:        name,
			Description: res.Chunk.Text,
			Score:       float64(res.Score),
		})
	}

	resp := toolAdvisorResp{Tools: tools, CacheHit: false}
	h.cache.Store(cacheKey, toolAdvisorCacheEntry{resp: resp, storedAt: time.Now()})
	writeJSON(w, http.StatusOK, resp)
}
