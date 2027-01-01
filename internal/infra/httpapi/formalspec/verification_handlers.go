// Package formalspec exposes HTTP endpoints for verification scaffolding, drift detection, and conformance verification.
package formalspec

import (
	"context"
	"net/http"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/formalspec"
	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// VerificationHandlers handles /tools/formal-spec.{verify-scaffold,verify-drift,proptest-scaffold,conformance-verify}.
type VerificationHandlers struct {
	svc              *app.VerificationService
	svcForWS         func(ctx context.Context, wsID string) *app.VerificationService
	conformanceForWS func(ctx context.Context, wsID string) *app.ConformanceService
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

// WithConformanceFactory configures dynamic workspace-scoped ConformanceService lookup.
func (h *VerificationHandlers) WithConformanceFactory(fn func(ctx context.Context, wsID string) *app.ConformanceService) *VerificationHandlers {
	h.conformanceForWS = fn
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
	mux.HandleFunc("POST /tools/formal-spec.proptest-scaffold", h.handleProptestScaffold)
	mux.HandleFunc("POST /tools/formal-spec.conformance-verify", h.handleConformanceVerify)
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
	ws := wsFrom(r, req.WorkspaceID)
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
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"spec": spec, "spock_stub": stub})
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
	ws := wsFrom(r, req.WorkspaceID)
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
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"card_id": req.CardID, "has_drift": hasDrift, "reports": reps})
		return
	}
	httputil.WriteError(w, http.StatusBadRequest, "spec_id or card_id is required")
}

func (h *VerificationHandlers) handleProptestScaffold(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string   `json:"workspace_id"`
		ID           string   `json:"id"`
		CardID       string   `json:"card_id"`
		Title        string   `json:"title"`
		SpecModule   string   `json:"spec_module"`
		Language     string   `json:"language"`
		Actions      []string `json:"actions"`
		Invariants   []string `json:"invariants"`
		CoveredFiles []string `json:"covered_files"`
		Persist      bool     `json:"persist"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.conformanceForWS == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "conformance service not configured")
		return
	}
	ws := wsFrom(r, req.WorkspaceID)
	res, spec, err := h.conformanceForWS(r.Context(), ws).ScaffoldProptest(r.Context(), app.ProptestScaffoldRequest{
		ID:           req.ID,
		CardID:       req.CardID,
		Title:        req.Title,
		SpecModule:   req.SpecModule,
		Language:     domain.ConformanceLanguage(req.Language),
		Actions:      req.Actions,
		Invariants:   req.Invariants,
		CoveredFiles: req.CoveredFiles,
		Persist:      req.Persist,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"scaffold": res, "spec": spec})
}

func (h *VerificationHandlers) handleConformanceVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID       string             `json:"workspace_id"`
		SpecID            string             `json:"spec_id"`
		CardID            string             `json:"card_id"`
		Title             string             `json:"title"`
		SpecPath          string             `json:"spec_path"`
		TraceSpecPath     string             `json:"trace_spec_path"`
		TraceConfigPath   string             `json:"trace_config_path"`
		TracePath         string             `json:"trace_path"`
		CoveragePath      string             `json:"coverage_path"`
		CoveragePctByFile map[string]float64 `json:"coverage_pct_by_file"`
		CoveredFiles      []string           `json:"covered_files"`
		Invariants        []string           `json:"invariants"`
		PrevSpecTLA       string             `json:"prev_spec_tla"`
		TimeoutSeconds    int                `json:"timeout_seconds"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.conformanceForWS == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "conformance service not configured")
		return
	}
	ws := wsFrom(r, req.WorkspaceID)
	res, err := h.conformanceForWS(r.Context(), ws).VerifyConformance(r.Context(), app.ConformanceVerifyRequest{
		WorkspaceID:       ws,
		SpecID:            req.SpecID,
		CardID:            req.CardID,
		Title:             req.Title,
		SpecPath:          req.SpecPath,
		TraceSpecPath:     req.TraceSpecPath,
		TraceConfigPath:   req.TraceConfigPath,
		TracePath:         req.TracePath,
		CoveragePath:      req.CoveragePath,
		CoveragePctByFile: req.CoveragePctByFile,
		CoveredFiles:      req.CoveredFiles,
		Invariants:        req.Invariants,
		PrevSpecTLA:       req.PrevSpecTLA,
		TimeoutSeconds:    req.TimeoutSeconds,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func wsFrom(r *http.Request, bodyWS string) string {
	if ws := strings.TrimSpace(bodyWS); ws != "" {
		return ws
	}
	return strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
}
