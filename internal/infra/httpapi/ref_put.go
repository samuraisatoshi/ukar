package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

const (
	// refPutBodyCap bounds the JSON body: 8 MiB of text may double through JSON escapes, plus envelope room.
	refPutBodyCap  = 16<<20 + 64<<10
	refPutMaxKind  = 64
	refPutTooLarge = "payload too large: max 8 MB of text (JSON body max 16 MB); store less or split it"
)

// RefPutter is the port the ref.put handler stores through.
type RefPutter interface {
	Put(ctx context.Context, scope ref.Scope, kind, text string) (string, error)
}

// RefPutHandlers serves POST /tools/ref.put: the proxy stores a full result and shows only the ref.
type RefPutHandlers struct {
	putter      RefPutter
	workspaceID string
	logger      *slog.Logger
}

// NewRefPutHandlers builds the handler; workspaceID is used when X-Ukar-Workspace is absent.
func NewRefPutHandlers(putter RefPutter, workspaceID string, logger *slog.Logger) *RefPutHandlers {
	if logger == nil {
		logger = slog.Default()
	}
	return &RefPutHandlers{putter: putter, workspaceID: workspaceID, logger: logger}
}

// Register attaches the endpoint to mux.
func (h *RefPutHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ref.put", h.handlePut)
}

type refPutReq struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

type refPutResp struct {
	Ref   string `json:"ref"`
	Size  int    `json:"size"`
	Lines int    `json:"lines"`
}

func (h *RefPutHandlers) handlePut(w http.ResponseWriter, r *http.Request) {
	var req refPutReq
	r.Body = http.MaxBytesReader(w, r.Body, refPutBodyCap)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, refPutTooLarge)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}
	if len(req.Kind) > refPutMaxKind {
		writeError(w, http.StatusBadRequest, "kind is longer than 64 characters")
		return
	}
	reference, err := h.putter.Put(r.Context(), RefScopeFromRequest(r, h.workspaceID), req.Kind, req.Text)
	if err != nil {
		h.writePutError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, refPutResp{Ref: reference, Size: len(req.Text), Lines: countLines(req.Text)})
}

// writePutError maps store errors; 5xx bodies are generic and the detail goes only to the server log.
func (h *RefPutHandlers) writePutError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifact.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, refPutTooLarge)
	case errors.Is(err, artifact.ErrNoSession):
		writeError(w, http.StatusBadRequest, "a session or a workspace-only scope is required")
	case errors.Is(err, artifact.ErrQuotaFull):
		h.logger.Warn("ref.put refused: quota full", "err", err)
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": artifact.ErrQuotaFull.Error()})
	case errors.Is(err, ref.ErrUnavailable):
		h.logger.Error("ref.put failed", "status", http.StatusServiceUnavailable, "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "reference store unavailable"})
	default:
		h.logger.Error("ref.put failed", "status", http.StatusInternalServerError, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// countLines counts lines the way ref paging does: a last line without "\n" still counts.
func countLines(text string) int {
	n := strings.Count(text, "\n")
	if !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}
