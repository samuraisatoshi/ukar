package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

// RefResolver is the port the ref.read handler pages through.
type RefResolver interface {
	ResolvePage(ctx context.Context, scope ref.Scope, reference string, p ref.Page) (ref.Chunk, error)
}

// RefReadHandlers serves POST /tools/ref.read (wire contract v1, CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
type RefReadHandlers struct {
	resolver    RefResolver
	workspaceID string
	logger      *slog.Logger
}

// NewRefReadHandlers builds the handler; workspaceID is used when X-Ukar-Workspace is absent.
func NewRefReadHandlers(resolver RefResolver, workspaceID string, logger *slog.Logger) *RefReadHandlers {
	if logger == nil {
		logger = slog.Default()
	}
	return &RefReadHandlers{resolver: resolver, workspaceID: workspaceID, logger: logger}
}

// Register attaches the endpoint to mux.
func (h *RefReadHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ref.read", h.handleRead)
}

type refReadReq struct {
	Ref        string `json:"ref"`
	Offset     int    `json:"offset"`
	CharOffset int    `json:"char_offset"`
	Limit      int    `json:"limit"`
}

type refReadResp struct {
	Ref        string `json:"ref"`
	TotalLines int    `json:"total_lines"`
	Offset     int    `json:"offset"`
	CharOffset int    `json:"char_offset"`
	Limit      int    `json:"limit"`
	Text       string `json:"text"`
	LineCut    bool   `json:"line_cut"`
	NextOffset *int   `json:"next_offset"`
	NextChar   *int   `json:"next_char"`
}

// RefScopeFromRequest is the one rule for a ref scope: X-Ukar-Workspace (else defaultWS) and X-Ukar-Session-ID.
// Every Put caller must use it; a request with no session header gives a WorkspaceOnly scope.
func RefScopeFromRequest(r *http.Request, defaultWS string) ref.Scope {
	scope := ref.Scope{WorkspaceID: r.Header.Get("X-Ukar-Workspace"), SessionID: r.Header.Get("X-Ukar-Session-ID")}
	if scope.WorkspaceID == "" {
		scope.WorkspaceID = defaultWS
	}
	scope.WorkspaceOnly = scope.SessionID == ""
	return scope
}

func (h *RefReadHandlers) handleRead(w http.ResponseWriter, r *http.Request) {
	var req refReadReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Offset < 0 || req.CharOffset < 0 {
		writeError(w, http.StatusBadRequest, "offset and char_offset must be >= 0")
		return
	}
	scope := RefScopeFromRequest(r, h.workspaceID)
	limit := ref.EffectiveLimit(req.Limit)
	chunk, err := h.resolver.ResolvePage(r.Context(), scope, req.Ref,
		ref.Page{Offset: req.Offset, CharOffset: req.CharOffset, Limit: limit})
	if err != nil {
		status, msg := refErrStatus(err)
		if status >= http.StatusInternalServerError {
			h.logger.Error("ref.read failed", "status", status, "ref", req.Ref, "err", err)
			// WriteError masks every 5xx text; the 503 body is already generic, so it is written as is.
			writeJSON(w, status, map[string]string{"error": msg})
			return
		}
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, refReadResp{Ref: req.Ref, TotalLines: chunk.TotalLines, Offset: req.Offset,
		CharOffset: req.CharOffset, Limit: limit, Text: chunk.Text, LineCut: chunk.LineCut,
		NextOffset: chunk.NextOffset, NextChar: chunk.NextChar})
}

// refErrStatus maps resolver errors; 5xx bodies are generic and the detail goes only to the server log.
func refErrStatus(err error) (int, string) {
	switch {
	case errors.Is(err, ref.ErrBadRef):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, ref.ErrExpired):
		return http.StatusNotFound, ref.ErrExpired.Error()
	case errors.Is(err, ref.ErrUnknownRef):
		return http.StatusNotFound, ref.ErrUnknownRef.Error()
	case errors.Is(err, ref.ErrForbidden):
		return http.StatusForbidden, ref.ErrForbidden.Error()
	case errors.Is(err, ref.ErrUnavailable):
		return http.StatusServiceUnavailable, "reference store unavailable"
	default:
		return http.StatusInternalServerError, "internal error"
	}
}
