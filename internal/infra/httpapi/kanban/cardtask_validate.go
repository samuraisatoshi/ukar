// Package kbhttp — CardTask validation and integration handlers (RF-17).
package kbhttp

import (
	"context"
	"net/http"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// CardTaskValidateHandlers exposes RF-17 validate + integrate endpoints.
// cardsFactory creates workspace-scoped CardReader instances per request so
// that the card parent is resolved in the effective workspace (CD-719).
type CardTaskValidateHandlers struct {
	repoFor         func(workspaceID string) domain.CardTaskRepository
	cardsFactory    func(workspaceID string) kanban.CardReader
	synthesizeFor   func(workspaceID string) *ctapp.SynthesizeService // optional — nil disables cardtask.synthesize and pre-integrate synthesis
	bootWorkspaceID string
	onValidate      func(ctx context.Context, wsID, taskID, cardID, topicHint string, approved bool, report string)
}

// WithSynthesis enables the optional cardtask.synthesize endpoint and wires
// pre-integrate synthesis into cardtask.integrate (RLM pattern — condenses N
// ValidationReports before the fan-in). nil (default) leaves both endpoints
// behaving exactly as the RF-17 baseline, with no LLM call.
func (h *CardTaskValidateHandlers) WithSynthesis(f func(string) *ctapp.SynthesizeService) *CardTaskValidateHandlers {
	h.synthesizeFor = f
	return h
}

// WithOnValidate attaches an optional post-validation callback.
func (h *CardTaskValidateHandlers) WithOnValidate(fn func(ctx context.Context, wsID, taskID, cardID, topicHint string, approved bool, report string)) *CardTaskValidateHandlers {
	h.onValidate = fn
	return h
}

// NewCardTaskValidateHandlers constructs both handlers. Reuses kanbanCardAdapter
// from cardtask_decompose.go to project kanban.Card → ctapp.CardSummary.
// cardsFactory must return a CardReader scoped to the given workspace ID.
func NewCardTaskValidateHandlers(cardsFactory func(string) kanban.CardReader, repoFor func(string) domain.CardTaskRepository) *CardTaskValidateHandlers {
	return &CardTaskValidateHandlers{
		repoFor:         repoFor,
		cardsFactory:    cardsFactory,
		bootWorkspaceID: "",
	}
}

// effectiveWS returns the workspace bound to this request: X-Ukar-Workspace
// header when present, else the boot-time default.
func (h *CardTaskValidateHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

// Register attaches endpoints to mux.
func (h *CardTaskValidateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/cardtask.validate", shape.Mutation(h.handleValidate, h.validateReceipt))
	mux.HandleFunc("POST /tools/cardtask.integrate", shape.Mutation(h.handleIntegrate, integrateReceipt))
	mux.HandleFunc("POST /tools/cardtask.synthesize", h.handleSynthesize)
}

func (h *CardTaskValidateHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID                  string   `json:"id"`
		Approved            bool     `json:"approved"`
		Report              string   `json:"report"`
		ViolatedCriteria    []string `json:"violated_criteria"`
		PremiseID           string   `json:"premise_id"`
		PremiseVerifiedID   string   `json:"premise_verified_id"`
		PremiseEvidenceKind string   `json:"premise_evidence_kind"`
		PremiseNotes        string   `json:"premise_notes"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	// Resolve card reader in the effective workspace per request (CD-719).
	wsID := h.effectiveWS(r)
	cards := h.cardsFactory(wsID)
	validateSvc := ctapp.NewValidationService(h.repoFor(wsID), &kanbanCardAdapter{r: cards})

	result, err := validateSvc.Validate(r.Context(), ctapp.ValidateRequest{
		TaskID:              req.ID,
		Approved:            req.Approved,
		Report:              req.Report,
		ViolatedCriteria:    req.ViolatedCriteria,
		PremiseID:           req.PremiseID,
		PremiseVerifiedID:   req.PremiseVerifiedID,
		PremiseEvidenceKind: req.PremiseEvidenceKind,
		PremiseNotes:        req.PremiseNotes,
	})
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if h.onValidate != nil {
		cardID := cardIDFromTask(req.ID)
		topicHint := req.PremiseID
		if topicHint == "" {
			topicHint = req.PremiseVerifiedID
		}
		h.onValidate(r.Context(), wsID, req.ID, cardID, topicHint, result.Approved, result.ValidationReport)
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *CardTaskValidateHandlers) handleIntegrate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CardID string `json:"card_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	wsID := h.effectiveWS(r)
	integrateSvc := ctapp.NewIntegrateService(h.repoFor(wsID))
	if h.synthesizeFor != nil {
		integrateSvc = integrateSvc.WithSynthesis(h.synthesizeFor(wsID))
	}
	result, err := integrateSvc.Integrate(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// handleSynthesize condenses a card's N ValidationReports into an
// IntegrationBrief without any FSM side-effect — a read-only dry-run that
// lets the caller inspect conflicts before calling cardtask.integrate.
func (h *CardTaskValidateHandlers) handleSynthesize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CardID string `json:"card_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	if h.synthesizeFor == nil {
		httputil.WriteError(w, http.StatusNotImplemented, "cardtask synthesis is not configured")
		return
	}
	wsID := h.effectiveWS(r)
	brief, err := h.synthesizeFor(wsID).Synthesize(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, brief)
}
