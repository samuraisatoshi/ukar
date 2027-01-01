// Package formalspec exposes HTTP endpoints for verification scaffolding and drift detection.
package formalspec

import (
	"context"
	"net/http"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// VerificationHandlers handles /tools/formal-spec.verify-scaffold and .verify-drift.
type VerificationHandlers struct {
	svc      *app.VerificationService
	svcForWS func(ctx context.Context, wsID string) *app.VerificationService
}

func NewVerificationHandlers(svc *app.VerificationService) *VerificationHandlers {
	return &VerificationHandlers{svc: svc}
}

// WithWorkspaceServiceFactory configures dynamic workspace-scoped VerificationService
// lookup so scaffold and drift checks operate against the active workspace repository.
func (h *VerificationHandlers) WithWorkspaceServiceFactory(fn func(ctx context.Context, wsID string) *app.VerificationService) *VerificationHandlers {
	h.svcForWS = fn
	return h
}

func (h *VerificationHandlers) serviceFor(ctx context.Context, wsID string) *app.VerificationService {
	if h.svcForWS != nil && strings.TrimSpace(wsID) != "" {
		if svc := h.svcForWS(ctx, strings.TrimSpace(wsID)); svc != nil {
			return svc
		}
	}
	return h.svc
}

func (h *VerificationHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/formal-spec.verify-scaffold", h.handleScaffold)
	mux.HandleFunc("POST /tools/formal-spec.verify-drift", h.handleDrift)
}

func (h *VerificationHandlers) handleScaffold(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string   `json:"workspace_id"`
		ID           string   `json:"id"`
		CardID       string   `json:"card_id"`
		Title        string   `json:"title"`
		Engine       string   `json:"engine"`
		CoveredFiles []string `json:"covered_files"`
		Invariants   []string `json:"invariants"`
		Persist      bool     `json:"persist"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := strings.TrimSpace(req.WorkspaceID)
	if ws == "" {
		ws = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	spec, stub, err := h.serviceFor(r.Context(), ws).Scaffold(r.Context(), app.ScaffoldRequest{
		ID:           req.ID,
		CardID:       req.CardID,
		Title:        req.Title,
		Engine:       req.Engine,
		CoveredFiles: req.CoveredFiles,
		Invariants:   req.Invariants,
		Persist:      req.Persist,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"spec":       spec,
		"spock_stub": stub,
	})
}

func (h *VerificationHandlers) handleDrift(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		SpecID      string `json:"spec_id"`
		CardID      string `json:"card_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := strings.TrimSpace(req.WorkspaceID)
	if ws == "" {
		ws = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	svc := h.serviceFor(r.Context(), ws)
	if req.SpecID != "" {
		rep, err := svc.CheckDrift(r.Context(), ws, req.SpecID)
		if err != nil {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, rep)
		return
	}
	if req.CardID != "" {
		reps, err := svc.CheckCardDrift(r.Context(), ws, req.CardID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		hasDrift := false
		for _, rep := range reps {
			if rep.HasDrift {
				hasDrift = true
				break
			}
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"card_id":   req.CardID,
			"has_drift": hasDrift,
			"reports":   reps,
		})
		return
	}
	httputil.WriteError(w, http.StatusBadRequest, "spec_id or card_id is required")
}
