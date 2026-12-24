// Package memoryhttp is the HTTP adapter of the memory tools: POST /tools/memory.audit and POST /tools/memory.index-rebuild.
// It takes no path: the service finds the memory folder of the workspace. It imports the memoryindex application,
// the memoryindex domain and httputil only.
package memoryhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	// maxBodyBytes is the largest request body: 64 KiB.
	maxBodyBytes = 64 << 10
	// workspaceHeader carries the workspace id of a request.
	workspaceHeader = "X-Ukar-Workspace"
	// modelFailedText is what the caller reads when the embedding model fails. The detail goes to the log.
	modelFailedText = "the local embedding model failed or did not answer; check that Ollama runs and that the embedding model is installed"
)

// Service is what the handlers need from the application.
type Service interface {
	Audit(ctx context.Context, workspaceID string, verify bool) (app.Report, error)
	Rebuild(ctx context.Context, workspaceID string, req app.RebuildRequest) (app.Rebuild, error)
}

// Handlers serves the memory endpoints on a Service.
type Handlers struct {
	svc Service
}

// NewHandlers builds the handlers. A nil service wraps ds.ErrInvalid.
func NewHandlers(svc Service) (*Handlers, error) {
	if svc == nil {
		return nil, fmt.Errorf("memory http: the service is nil: %w", ds.ErrInvalid)
	}
	return &Handlers{svc: svc}, nil
}

// Register attaches both routes to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/memory.audit", h.handleAudit)
	mux.HandleFunc("POST /tools/memory.index-rebuild", h.handleRebuild)
}

type auditReq struct {
	Verify bool `json:"verify"`
}

type rebuildReq struct {
	Confirm bool     `json:"confirm"`
	MinTop3 *float64 `json:"min_top3"`
	MaxDrop *float64 `json:"max_drop"`
}

func (h *Handlers) handleAudit(w http.ResponseWriter, r *http.Request) {
	var in auditReq
	ws, ok := prepare(w, r, &in)
	if !ok {
		return
	}
	rep, err := h.svc.Audit(r.Context(), ws, in.Verify)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, auditOf(rep))
}

func (h *Handlers) handleRebuild(w http.ResponseWriter, r *http.Request) {
	var in rebuildReq
	ws, ok := prepare(w, r, &in)
	if !ok {
		return
	}
	req := app.RebuildRequest{Confirm: in.Confirm, MaxDrop: in.MaxDrop}
	if in.MinTop3 != nil {
		req.MinTop3 = *in.MinTop3
	}
	res, err := h.svc.Rebuild(r.Context(), ws, req)
	switch {
	case errors.Is(err, ds.ErrRefused), errors.Is(err, ds.ErrConflict):
		// The caller gets the reason and the numbers: they decide what to change.
		writeJSON(w, http.StatusConflict, refusalOf(res, err))
	case err != nil:
		fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, rebuildOf(res))
	}
}

// prepare reads the workspace and decodes the body. Every failure is a 400 that is already written.
func prepare(w http.ResponseWriter, r *http.Request, dst any) (string, bool) {
	if err := decode(w, r, dst); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	ws := strings.TrimSpace(r.Header.Get(workspaceHeader))
	if ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "the request has no workspace id (header "+workspaceHeader+")")
		return "", false
	}
	return ws, true
}

// decode reads one JSON object of at most maxBodyBytes. An unknown field, such as a path, is an error.
func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return fmt.Errorf("request body is larger than %d bytes", maxBodyBytes)
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON body: data after the request object")
	}
	return nil
}

// statusOf maps an error of the service to an HTTP status. The order of the cases decides a mixed error:
// a model call that the local-only rule refused is a 403, and not a failure of the model.
func statusOf(err error) int {
	switch {
	case errors.Is(err, ds.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, ds.ErrOutsideProjects), errors.Is(err, ds.ErrNotLocal):
		return http.StatusForbidden
	case errors.Is(err, ds.ErrNoMemory):
		return http.StatusNotFound
	case errors.Is(err, ds.ErrRefused), errors.Is(err, ds.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, ds.ErrModelFailed):
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}

// fail writes the error of the service. A 5xx never carries the detail: it goes to the log.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	status := statusOf(err)
	if status == http.StatusBadGateway {
		slog.ErrorContext(r.Context(), "memory tool: the embedding model failed", "err", err)
		httputil.WriteJSON(w, status, map[string]string{"error": modelFailedText})
		return
	}
	httputil.WriteError(w, status, err.Error())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("memory http: write the answer: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // the status is sent: a failed write has no other channel
}
