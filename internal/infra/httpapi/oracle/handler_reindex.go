// Package oracle — handler_reindex.go
// HTTP handler for oracle.reindex (CD-1066): full rebuild of the oracle RAG
// namespace from guides on disk — audits each file, removes orphans, reindexes.
// CD-1179: runs detached from the request connection (context.Background) so an
// ~80s connection timeout can no longer cancel the ~80s Ollama-embedding rebuild
// before its final upsert commits (which left the index stale).
package oracle

import (
	"context"
	"net/http"
	"sync"
	"time"

	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleReindexHandlers wires oracle.reindex + oracle.reindex-status into the mux.
type OracleReindexHandlers struct {
	svc *oracleapp.ReindexService

	mu         sync.Mutex
	running    bool
	lastResult *oracleapp.ReindexResult
	lastError  string
	lastFinish time.Time
}

// NewOracleReindexHandlers returns handlers backed by the given ReindexService.
func NewOracleReindexHandlers(svc *oracleapp.ReindexService) *OracleReindexHandlers {
	return &OracleReindexHandlers{svc: svc}
}

// Register attaches oracle.reindex and oracle.reindex-status to mux.
func (h *OracleReindexHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.reindex", h.handleReindex)
	mux.HandleFunc("POST /tools/oracle.reindex-status", h.handleStatus)
}

// RunStartup executes a boot-time auto-reindex under the same running guard as
// POST /tools/oracle.reindex so manual reindex calls cannot overlap startup indexing.
func (h *OracleReindexHandlers) RunStartup(fn func() error) bool {
	if fn == nil {
		return false
	}
	h.mu.Lock()
	if h.running {
		h.mu.Unlock()
		return false
	}
	h.running = true
	h.mu.Unlock()

	go func() {
		err := fn()
		h.mu.Lock()
		h.running = false
		h.lastFinish = time.Now().UTC()
		if err != nil {
			h.lastError = err.Error()
		} else {
			h.lastError = ""
		}
		h.mu.Unlock()
	}()
	return true
}

// handleReindex starts a reindex detached from the request connection and returns
// immediately (202). A single run at a time; concurrent requests get "already
// running". Poll oracle.reindex-status for completion.
func (h *OracleReindexHandlers) handleReindex(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	if h.running {
		h.mu.Unlock()
		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"status": "already running"})
		return
	}
	h.running = true
	h.mu.Unlock()

	go func() {
		res, err := h.svc.Reindex(context.Background())
		h.mu.Lock()
		h.running = false
		h.lastFinish = time.Now().UTC()
		if err != nil {
			h.lastError = err.Error()
			h.lastResult = nil
		} else {
			h.lastError = ""
			h.lastResult = &res
		}
		h.mu.Unlock()
	}()

	httputil.WriteJSON(w, http.StatusAccepted, map[string]any{"status": "started"})
}

// handleStatus reports whether a reindex is running and the last run's outcome.
func (h *OracleReindexHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	resp := map[string]any{"running": h.running}
	if !h.lastFinish.IsZero() {
		resp["last_finished"] = h.lastFinish.Format(time.RFC3339)
	}
	if h.lastError != "" {
		resp["last_error"] = h.lastError
	}
	if h.lastResult != nil {
		resp["last_result"] = h.lastResult
		resp["violations_skipped_count"] = len(h.lastResult.ViolationsSkipped)
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
