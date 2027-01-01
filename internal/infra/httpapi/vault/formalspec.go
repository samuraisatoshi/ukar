package vaulthttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// FormalSpecSvc is the domain surface consumed by HTTP handlers.
type FormalSpecSvc interface {
	Analyze(ctx context.Context, fs formalspec.FormalSpec) (formalspec.AnalyzeResult, error)
	Validate(ctx context.Context, fs formalspec.FormalSpec) (formalspec.ValidateResult, error)
	Report(fs formalspec.FormalSpec) formalspec.ReportResult
}

// FormalSpecHandlers dispatches POST /tools/formal-spec.* requests.
type FormalSpecHandlers struct {
	svc    FormalSpecSvc
	mc     formalspec.ModelChecker
	wsRoot func(ctx context.Context, wsID string) string
}

// NewFormalSpecHandlers constructs FormalSpecHandlers. mc is the engine.
// A nil mc makes every engine call answer 424.
func NewFormalSpecHandlers(mc formalspec.ModelChecker) *FormalSpecHandlers {
	return &FormalSpecHandlers{svc: newFormalSpecSvc(mc), mc: mc}
}

// WithWorkspaceRootResolver configures dynamic repo root lookup by workspace ID
// so formal-spec.tlc-run resolves specs inside the active workspace checkout.
func (h *FormalSpecHandlers) WithWorkspaceRootResolver(fn func(ctx context.Context, wsID string) string) *FormalSpecHandlers {
	h.wsRoot = fn
	return h
}

// Register attaches every formal-spec endpoint to mux.
func (h *FormalSpecHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/formal-spec.analyze", h.handleAnalyze)
	mux.HandleFunc("POST /tools/formal-spec.validate", h.handleValidate)
	mux.HandleFunc("POST /tools/formal-spec.report", h.handleReport)
}

// ── Request DTO ──────────────────────────────────────────────────────────────

type formalSpecReq struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Constraints []string `json:"constraints"`
	Properties  []string `json:"properties"`
	Status      string   `json:"status"`
	// Spec is an optional raw TLA+ spec string.
	// The tools read an inline spec from the id field, not from this field.
	Spec string `json:"spec,omitempty"`
}

func (r formalSpecReq) toDomain() formalspec.FormalSpec {
	return formalspec.FormalSpec{
		ID:          r.ID,
		Title:       r.Title,
		Constraints: r.Constraints,
		Properties:  r.Properties,
		Status:      r.Status,
	}
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *FormalSpecHandlers) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var req formalSpecReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	result, err := h.svc.Analyze(r.Context(), req.toDomain())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FormalSpecHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req formalSpecReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" && req.Spec == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title or spec is required")
		return
	}
	result, err := h.svc.Validate(r.Context(), req.toDomain())
	if err != nil {
		writeEngineError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FormalSpecHandlers) handleReport(w http.ResponseWriter, r *http.Request) {
	var req formalSpecReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	result := h.svc.Report(req.toDomain())
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── Service implementation ───────────────────────────────────────────────────

// formalSpecService runs the domain logic. An inline TLA+ spec goes to the model checker.
type formalSpecService struct {
	mc formalspec.ModelChecker // nil when no engine is configured
}

func newFormalSpecSvc(mc formalspec.ModelChecker) FormalSpecSvc {
	return &formalSpecService{mc: mc}
}

// parse runs the parse check. A missing engine is an error and never a skip.
func (s *formalSpecService) parse(ctx context.Context, spec string) (formalspec.ParseResult, error) {
	if s.mc == nil {
		return formalspec.ParseResult{}, fmt.Errorf("%w: no model checker is configured", formalspec.ErrEngineUnavailable)
	}
	return s.mc.Parse(ctx, spec)
}

func (s *formalSpecService) Analyze(ctx context.Context, fs formalspec.FormalSpec) (formalspec.AnalyzeResult, error) {
	result := formalspec.Analyze(fs)
	// The ID field is an inline TLA+ spec when it begins with "---- MODULE".
	if !isInlineSpec(fs.ID) {
		return result, nil
	}
	pr, err := s.parse(ctx, fs.ID)
	if err != nil {
		return result, err
	}
	if pr.Valid {
		result.Suggestions = append(result.Suggestions, "tlc-rs: the spec parses and passes the semantic check")
		return result, nil
	}
	result.Missing = append(result.Missing, "tlc-rs: "+firstError(pr))
	result.Complete = false
	return result, nil
}

func (s *formalSpecService) Validate(ctx context.Context, fs formalspec.FormalSpec) (formalspec.ValidateResult, error) {
	if isInlineSpec(fs.ID) {
		pr, err := s.parse(ctx, fs.ID)
		if err != nil {
			return formalspec.ValidateResult{}, err
		}
		return formalspec.ValidateResult{ID: fs.ID[:min(32, len(fs.ID))], Valid: pr.Valid, Errors: pr.Errors}, nil
	}
	return formalspec.Validate(fs), nil
}

func (s *formalSpecService) Report(fs formalspec.FormalSpec) formalspec.ReportResult {
	return formalspec.Report(fs)
}

func isInlineSpec(s string) bool {
	return len(s) > 10 && (s[:10] == "---- MODUL" || s[:4] == "----")
}

func firstError(pr formalspec.ParseResult) string {
	if len(pr.Errors) == 0 {
		return "the spec is not valid"
	}
	return pr.Errors[0]
}

// writeEngineError answers 424 with the message when the engine is unavailable. Any other error is a 500.
func writeEngineError(w http.ResponseWriter, err error) {
	if errors.Is(err, formalspec.ErrEngineUnavailable) {
		httputil.WriteError(w, http.StatusFailedDependency, err.Error())
		return
	}
	httputil.WriteError(w, http.StatusInternalServerError, err.Error())
}
