package kbhttp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerLifecycle attaches epic and governance endpoints to mux.
// Sprint handlers live in registerBoard (board.go).
func (h *KanbanHandlers) registerLifecycle(mux *http.ServeMux) {
	// Epic.
	mux.HandleFunc("POST /tools/kanban.epic-create", h.handleEpicCreate)
	mux.HandleFunc("POST /tools/kanban.epic-get", h.handleEpicGet)
	mux.HandleFunc("POST /tools/kanban.epic-start", h.handleEpicStart)
	mux.HandleFunc("POST /tools/kanban.epic-pause", h.handleEpicPause)
	mux.HandleFunc("POST /tools/kanban.epic-complete", h.handleEpicComplete)
	mux.HandleFunc("POST /tools/kanban.epic-approve", h.handleEpicApprove)
	mux.HandleFunc("POST /tools/kanban.epic-list", h.handleEpicList)
	mux.HandleFunc("POST /tools/kanban.epic-update", h.handleEpicUpdate)
	mux.HandleFunc("POST /tools/kanban.epic-delete", h.handleEpicDelete)
	// Governance + gates.
	mux.HandleFunc("POST /tools/kanban.next-step", h.handleNextStep)
	mux.HandleFunc("POST /tools/kanban.governance-validate", h.handleGovernanceValidate)
	mux.HandleFunc("POST /tools/kanban.governance-policies", h.handleGovernancePolicies)
	mux.HandleFunc("POST /tools/kanban.gate-list", h.handleGateList)
	mux.HandleFunc("POST /tools/kanban.gate-run", h.handleGateRun)
	mux.HandleFunc("POST /tools/kanban.gate-pass", shape.Mutation(h.handleGatePass, h.gateReceipt(kanban.GatePassed)))
	mux.HandleFunc("POST /tools/kanban.gate-fail", shape.Mutation(h.handleGateFail, h.gateReceipt(kanban.GateFailed)))
	mux.HandleFunc("POST /tools/kanban.gate-skip", shape.Mutation(h.handleGateSkip, h.gateReceipt(kanban.GateSkipped)))
	mux.HandleFunc("POST /tools/kanban.card-waive-formal-drift", h.handleCardWaiveFormalDrift)
}

// ---------------------------------------------------------------------------
// Epic
// ---------------------------------------------------------------------------

type epicCreateReq struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Priority     string `json:"priority"`
	WorkspaceID  string `json:"workspace_id,omitempty"`
	ObjectiveID  string `json:"objective_id,omitempty"`
	CapabilityID string `json:"capability_id,omitempty"`
	ProblemID    string `json:"problem_id,omitempty"`
	ProblemTitle string `json:"problem_title,omitempty"`
}

type epicApproveReq struct {
	ID      string `json:"id"`
	ByHuman bool   `json:"by_human"`
}

func (r epicCreateReq) ontologyHints() kbapp.EpicOntologyHints {
	return kbapp.EpicOntologyHints{
		ObjectiveID:  r.ObjectiveID,
		CapabilityID: r.CapabilityID,
		ProblemID:    r.ProblemID,
		ProblemTitle: r.ProblemTitle,
	}
}

func (h *KanbanHandlers) handleEpicCreate(w http.ResponseWriter, r *http.Request) {
	var req epicCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and title are required")
		return
	}
	ws, ok := h.requireWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id obrigatorio")
		return
	}
	e, err := h.epicSvcFor(ws).Create(r.Context(), req.ID, req.Title, req.Description, kanban.Priority(req.Priority))
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	hints := req.ontologyHints()
	if h.d.OnEpicOntology != nil && (hints.ObjectiveID != "" || hints.CapabilityID != "" || hints.ProblemID != "" || hints.ProblemTitle != "") {
		h.d.OnEpicOntology(r.Context(), ws, e, hints)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": e.ID})
}

func (h *KanbanHandlers) handleEpicGet(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	e, err := h.epicSvc(r).Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, e)
}

func (h *KanbanHandlers) handleEpicStart(w http.ResponseWriter, r *http.Request) {
	h.byID(w, r, h.epicSvc(r).Start)
}

func (h *KanbanHandlers) handleEpicPause(w http.ResponseWriter, r *http.Request) {
	h.byID(w, r, h.epicSvc(r).Pause)
}

func (h *KanbanHandlers) handleEpicComplete(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.validateEpicAdversarialGate(r, req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	if err := h.epicSvc(r).Complete(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

// validateEpicAdversarialGate runs the CD-EPIC-ADVERSARIAL-GATE pre-check
// before an epic may complete, mirroring validateSddTlaGatePass's placement
// ahead of the actual transition. Fail-open when the gate isn't wired and on
// an indeterminate verdict — same discipline as CD-ANTAGONIST-GATE-PRODUCTION:
// an unreachable or off-schema antagonist must never silently block every
// epic in the workspace. Only an explicit refutation blocks.
func (h *KanbanHandlers) validateEpicAdversarialGate(r *http.Request, epicID string) error {
	svc := h.epicGateSvc(r)
	if svc == nil {
		return nil
	}
	verdict, err := svc.Evaluate(r.Context(), epicID)
	if err != nil {
		return err
	}
	if verdict.IsRefuted() {
		return fmt.Errorf("%w: %s", kanban.ErrEpicAdversarialGateRefuted, strings.Join(verdict.Findings, "; "))
	}
	return nil
}

func (h *KanbanHandlers) handleEpicApprove(w http.ResponseWriter, r *http.Request) {
	var req epicApproveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.epicSvc(r).Approve(r.Context(), req.ID, req.ByHuman); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

// epicSummary is the slim projection returned by kanban.epic-list (CD-675).
type epicSummary struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
}

func (h *KanbanHandlers) handleEpicList(w http.ResponseWriter, r *http.Request) {
	list, err := h.epicsRepo(r).ListEpics(r.Context())
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	out := make([]epicSummary, len(list))
	for i, e := range list {
		out[i] = epicSummary{ID: e.ID, Title: e.Title, Status: string(e.Status), Priority: string(e.Priority)}
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}

type epicUpdateReq struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Priority     string `json:"priority"`
	ObjectiveID  string `json:"objective_id,omitempty"`
	CapabilityID string `json:"capability_id,omitempty"`
	ProblemID    string `json:"problem_id,omitempty"`
	ProblemTitle string `json:"problem_title,omitempty"`
}

func (h *KanbanHandlers) handleEpicUpdate(w http.ResponseWriter, r *http.Request) {
	var req epicUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.epicSvc(r).Update(r.Context(), req.ID, req.Title, req.Description, kanban.Priority(req.Priority)); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	hints := kbapp.EpicOntologyHints{
		ObjectiveID:  req.ObjectiveID,
		CapabilityID: req.CapabilityID,
		ProblemID:    req.ProblemID,
		ProblemTitle: req.ProblemTitle,
	}
	if h.d.OnEpicOntology != nil && (hints.ObjectiveID != "" || hints.CapabilityID != "" || hints.ProblemID != "" || hints.ProblemTitle != "") {
		if e, gerr := h.epicSvc(r).Get(r.Context(), req.ID); gerr == nil {
			h.d.OnEpicOntology(r.Context(), h.effectiveWS(r), e, hints)
		}
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleEpicDelete(w http.ResponseWriter, r *http.Request) {
	h.byID(w, r, h.epicSvc(r).Delete)
}

// ---------------------------------------------------------------------------
// Governance + gates
// ---------------------------------------------------------------------------

type gateReq struct {
	CardID   string `json:"card_id"`
	Phase    string `json:"phase"`
	Name     string `json:"name"`
	Evidence string `json:"evidence"`
	Actor    string `json:"actor,omitempty"`
}

func (h *KanbanHandlers) handleNextStep(w http.ResponseWriter, r *http.Request) {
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
	act, err := h.govSvc(r).NextStep(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	// Enrich live next-step responses with typed playbook steps, principles, and ontology brief.
	if act.WorkType == "" || (h.d.OntologyBrief != nil && act.OntologyBrief == "") {
		if cr := h.cardsReaderForReq(r, ""); cr != nil {
			if c, gerr := cr.GetCard(r.Context(), req.CardID); gerr == nil {
				if act.WorkType == "" {
					wt := kanban.ClassifyWorkType(c)
					act.WorkType = wt
					act.PlaybookSteps = kanban.PlaybookFor(wt, c.Status)
					act.Principles = kanban.PrinciplesFor(wt, c.Status)
				}
				if h.d.OntologyBrief != nil && act.OntologyBrief == "" {
					act.OntologyBrief = h.d.OntologyBrief(r.Context(), h.effectiveWS(r), c.ID, c.Title)
				}
			}
		}
	}
	if act.ToStatus == kanban.StatusDone && !act.Blocked {
		type withHint struct {
			kanban.Action
			KBSuggestion string `json:"kb_suggestion,omitempty"`
		}
		httputil.WriteJSON(w, http.StatusOK, withHint{
			Action:       act,
			KBSuggestion: "Card closing - document the solution: workspace_kb-add workspace_id=<id> problem='...' solution='...'",
		})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, act)
}

func (h *KanbanHandlers) handleGovernanceValidate(w http.ResponseWriter, r *http.Request) {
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
	act, err := h.govSvc(r).Validate(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"allowed":    !act.Blocked,
		"intent":     act.Intent,
		"reason":     act.Description,
		"nextAction": act,
	})
}

func (h *KanbanHandlers) handleGovernancePolicies(w http.ResponseWriter, r *http.Request) {
	policies, err := h.govSvc(r).Policies(r.Context())
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"policies": policies})
}

func (h *KanbanHandlers) handleGateList(w http.ResponseWriter, r *http.Request) {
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
	gates, err := h.govSvc(r).ListGates(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"gates": gates})
}

func (h *KanbanHandlers) handleGateRun(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeGate(w, r)
	if !ok {
		return
	}
	h.finishGate(w, h.govSvc(r).RunGate(r.Context(), req.CardID, req.Phase, req.Name))
}

func (h *KanbanHandlers) handleGatePass(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeGate(w, r)
	if !ok {
		return
	}
	if !auditGroomingOverride(w, r, "pass", req) {
		return
	}
	if (req.Phase == "ready" || req.Phase == "grooming") && req.Name == "sdd-tla" {
		if err := h.validateSddTlaGatePass(r, req.CardID); err != nil {
			httputil.WriteError(w, kanbanErr(err), err.Error())
			return
		}
	}
	h.finishGate(w, h.govSvc(r).PassGate(r.Context(), req.CardID, req.Phase, req.Name, req.Evidence))
}

func (h *KanbanHandlers) validateSddTlaGatePass(r *http.Request, cardID string) error {
	card, err := h.cardsReaderForReq(r, "").GetCard(r.Context(), cardID)
	if err != nil {
		return err
	}
	if card.ScopeDoc == "" {
		return kanban.ErrSddTlaPreconditionNotMet
	}
	gates, err := h.govSvc(r).ListGates(r.Context(), cardID)
	if err != nil {
		return err
	}
	for _, g := range gates {
		if g.Name == "tla-check" && g.Status == kanban.GatePassed {
			return nil
		}
	}
	return kanban.ErrSddTlaPreconditionNotMet
}

func (h *KanbanHandlers) handleGateFail(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeGate(w, r)
	if !ok {
		return
	}
	h.finishGate(w, h.govSvc(r).FailGate(r.Context(), req.CardID, req.Phase, req.Name, req.Evidence))
}

type skipGateWithActorSvc interface {
	SkipGateWithActor(ctx context.Context, cardID, phase, name, actor, justification string) error
}

type waiveFormalDriftSvc interface {
	WaiveFormalDrift(ctx context.Context, cardID, actor, reason string) error
}

func (h *KanbanHandlers) resolveVerifiedActor(r *http.Request, bodyActor string) string {
	// In production h.actorFromReq is always wired; never fall back to unverified body/headers.
	if h.actorFromReq != nil {
		return strings.TrimSpace(h.actorFromReq(r))
	}
	if sid := strings.TrimSpace(r.Header.Get("X-Ukar-Session-ID")); sid != "" {
		return sid
	}
	if ag := strings.TrimSpace(r.Header.Get("X-Ukar-Agent")); ag != "" {
		return ag
	}
	return strings.TrimSpace(bodyActor)
}

func (h *KanbanHandlers) handleGateSkip(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeGate(w, r)
	if !ok {
		return
	}
	if !auditGroomingOverride(w, r, "skip", req) {
		return
	}
	actor := h.resolveVerifiedActor(r, req.Actor)
	gov := h.govSvc(r)
	if sa, ok := gov.(skipGateWithActorSvc); ok {
		h.finishGate(w, sa.SkipGateWithActor(r.Context(), req.CardID, req.Phase, req.Name, actor, req.Evidence))
		return
	}
	h.finishGate(w, gov.SkipGate(r.Context(), req.CardID, req.Phase, req.Name, req.Evidence))
}

func (h *KanbanHandlers) handleCardWaiveFormalDrift(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CardID      string `json:"card_id"`
		Reason      string `json:"reason"`
		Actor       string `json:"actor,omitempty"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.CardID) == "" || strings.TrimSpace(req.Reason) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id and reason are required")
		return
	}
	actor := h.resolveVerifiedActor(r, req.Actor)
	svc := h.cardSvcFor(r, req.WorkspaceID)
	ws, ok := svc.(waiveFormalDriftSvc)
	if !ok {
		httputil.WriteError(w, http.StatusNotImplemented, "formal drift waiver not configured")
		return
	}
	if err := ws.WaiveFormalDrift(r.Context(), req.CardID, actor, req.Reason); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "card_id": req.CardID, "actor": actor})
}

func auditGroomingOverride(w http.ResponseWriter, r *http.Request, action string, req gateReq) bool {
	if req.Phase != "grooming" {
		return true
	}
	if strings.TrimSpace(req.Evidence) == "" {
		httputil.WriteError(w, http.StatusBadRequest,
			"override of grooming gate '"+req.Name+"' requires non-empty evidence (EP-078 W3 audited override)")
		return false
	}
	slog.InfoContext(r.Context(), "grooming gate override",
		"card_id", req.CardID, "gate", req.Name, "action", action,
		"deciding_layer", string(kanban.LayerOverride), "evidence", req.Evidence)
	return true
}
