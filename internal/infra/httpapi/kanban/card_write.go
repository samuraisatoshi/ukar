package kbhttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerCardWrite attaches card write endpoints to mux. Every card write is
// wrapped with authWrite so a cross-workspace write is authorized by group
// membership (EP-ORCH-GROUP-OPS, CD-ORCHOPS-A1). workspace-reassign keeps its own
// source/target semantics and is not wrapped.
func (h *KanbanHandlers) registerCardWrite(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.card-create", h.authWrite(h.handleCardCreate))
	mux.HandleFunc("POST /tools/kanban.card-move", h.authWrite(shape.Mutation(h.handleCardMove, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-assign", h.authWrite(shape.Mutation(h.handleCardAssign, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-criteria-add", h.authWrite(shape.Mutation(h.handleCardCriteriaAdd, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-criteria-meet", h.authWrite(shape.Mutation(h.handleCardCriteriaMeet, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-git-state", h.authWrite(h.handleCardGitState))
	mux.HandleFunc("POST /tools/kanban.card-depends-on", h.authWrite(shape.Mutation(h.handleCardDependsOn, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-depends-on-remove", h.authWrite(h.handleCardDependsOnRemove))
	mux.HandleFunc("POST /tools/kanban.card-update", h.authWrite(shape.Mutation(h.handleCardUpdate, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-delete", h.authWrite(h.handleCardDelete))
	mux.HandleFunc("POST /tools/kanban.card-assign-sprint", h.authWrite(shape.Mutation(h.handleCardAssignSprint, h.assignSprintReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-assign-epic", h.authWrite(shape.Mutation(h.handleCardAssignEpic, h.cardReceipt)))
	mux.HandleFunc("POST /tools/kanban.card-scope-doc", h.authWrite(h.handleCardScopeDoc))
	mux.HandleFunc("POST /tools/kanban.card-blocked-by", h.authWrite(h.handleCardBlockedBy))
	mux.HandleFunc("POST /tools/kanban.card-unblock", h.authWrite(h.handleCardUnblock))
	mux.HandleFunc("POST /tools/kanban.card-close", h.authWrite(h.handleCardClose))
	mux.HandleFunc("POST /tools/kanban.workspace-reassign", h.handleWorkspaceReassign)
}

// authWrite wraps a card write handler with the cross-workspace authorization gate
// (CD-ORCHOPS-A1). Actor = the request's own workspace (X-Ukar-Workspace header / boot
// default); target = the body's workspace_id (else the header). When actor != target
// the write is allowed only if the Authorizer permits it (orchestrator→component
// within a group), else 403. A nil Authorizer disables the gate (backward-compat).
// The body is buffered and restored so the wrapped handler can decode it again.
func (h *KanbanHandlers) authWrite(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.d.Authorizer == nil {
			next(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "cannot read request body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var probe struct {
			WorkspaceID string `json:"workspace_id"`
		}
		_ = json.Unmarshal(body, &probe)
		target := probe.WorkspaceID
		if target == "" {
			target = r.Header.Get("X-Ukar-Workspace")
		}
		target = h.canonicalizeWS(r.Context(), target)
		actor := h.effectiveWS(r)
		if target != "" && actor != "" && !strings.EqualFold(actor, target) {
			ok, aerr := h.d.Authorizer.IsAuthorized(r.Context(), actor, target)
			if aerr != nil {
				httputil.WriteError(w, http.StatusInternalServerError, "authorization check failed")
				return
			}
			if !ok {
				httputil.WriteError(w, http.StatusForbidden,
					fmt.Sprintf("workspace %q is not authorized to operate on workspace %q", actor, target))
				return
			}
		}
		next(w, r)
	}
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type cardCreateReq struct {
	WorkspaceID string   `json:"workspace_id"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Priority    string   `json:"priority"`
	Criteria    []string `json:"criteria"`
	cardOntologyReq
}

type cardMoveReq struct {
	ID          string `json:"id"`
	To          string `json:"to"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	// Force bypasses the review freshness gate (CD-887). Requires Reason.
	Force  bool   `json:"force,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type cardAssignReq struct {
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	SprintID    string `json:"sprint_id"`
	EpicID      string `json:"epic_id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

type cardCriterionReq struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Index       int    `json:"index"`
	RuleID      string `json:"rule_id,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

type cardGitStateReq struct {
	ID          string `json:"id"`
	Phase       string `json:"phase"`
	Branch      string `json:"branch"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

// cardCostDTO is the card's accumulated AI cost attached to a card-move response (CD-736).
type cardCostDTO struct {
	CostUSD        float64 `json:"costUsd"`
	CostUSDDisplay string  `json:"costUsdDisplay"`
	TotalTokens    int64   `json:"totalTokens"`
	RecordCount    int64   `json:"recordCount"`
}

// cardMoveResp is the card-move response envelope.
type cardMoveResp struct {
	OK   bool         `json:"ok"`
	Cost *cardCostDTO `json:"cost,omitempty"`
}

// workspaceReassignReq is the payload for kanban.workspace-reassign (CD-685).
type workspaceReassignReq struct {
	SourceWorkspaceID string   `json:"source_workspace_id"`
	TargetWorkspaceID string   `json:"target_workspace_id"`
	EpicIDs           []string `json:"epic_ids"`
	SprintIDs         []string `json:"sprint_ids"`
	CardIDs           []string `json:"card_ids"`
}

// workspaceReassignResp reports how many rows of each kind were re-stamped.
type workspaceReassignResp struct {
	Epics   int `json:"epics"`
	Sprints int `json:"sprints"`
	Cards   int `json:"cards"`
}

// cardAssignSprintResp is the response envelope for kanban.card-assign-sprint.
type cardAssignSprintResp struct {
	CardID           string  `json:"card_id"`
	SprintID         string  `json:"sprint_id"`
	AlignmentScore   float64 `json:"alignment_score"`
	AlignmentWarning string  `json:"alignment_warning,omitempty"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *KanbanHandlers) handleCardCreate(w http.ResponseWriter, r *http.Request) {
	var req cardCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws, ok := h.requireWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id obrigatorio")
		return
	}
	req.WorkspaceID = ws
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	svc := h.cardSvcFor(r, req.WorkspaceID)
	crit := buildCriteriaWithRules(req.Criteria)
	c, err := svc.Create(r.Context(), req.WorkspaceID, req.ID, req.Title, req.Description, kanban.Priority(req.Priority), crit)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	h.applyCardOntologyRefs(r.Context(), svc, c.ID, req.cardOntologyReq)
	httputil.WriteJSON(w, http.StatusOK, toSlimCard(c))
}

func (h *KanbanHandlers) handleCardMove(w http.ResponseWriter, r *http.Request) {
	var req cardMoveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.To == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and to are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	err := cardSvc.Move(r.Context(), req.ID, kanban.CardStatus(req.To))
	if errors.Is(err, kanban.ErrReviewGateStale) && req.Force {
		if req.Reason == "" {
			httputil.WriteError(w, http.StatusBadRequest, "force=true requires a non-empty reason")
			return
		}
		slog.WarnContext(r.Context(), "review-gate bypassed", "card", req.ID, "reason", req.Reason)
		err = cardSvc.MoveForced(r.Context(), req.ID)
	}
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	resp := cardMoveResp{OK: true}
	if h.d.CardCost != nil {
		if info, ok := h.d.CardCost.CardCost(r.Context(), req.ID); ok {
			resp.Cost = &cardCostDTO{
				CostUSD:        info.CostUSD,
				CostUSDDisplay: fmt.Sprintf("US$ %.2f", info.CostUSD),
				TotalTokens:    info.TotalTokens,
				RecordCount:    info.RecordCount,
			}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *KanbanHandlers) handleWorkspaceReassign(w http.ResponseWriter, r *http.Request) {
	var req workspaceReassignReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.d.Reassign == nil {
		httputil.WriteError(w, http.StatusNotImplemented, "workspace reassign not configured")
		return
	}
	source := req.SourceWorkspaceID
	if source == "" {
		source = h.effectiveWS(r)
	}
	res, err := h.d.Reassign.Reassign(r.Context(), source, req.TargetWorkspaceID, req.EpicIDs, req.SprintIDs, req.CardIDs)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, workspaceReassignResp{Epics: res.Epics, Sprints: res.Sprints, Cards: res.Cards})
}

func (h *KanbanHandlers) handleCardAssign(w http.ResponseWriter, r *http.Request) {
	var req cardAssignReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	var err error
	switch {
	case req.Agent != "":
		err = cardSvc.Assign(r.Context(), req.ID, req.Agent)
	case req.SprintID != "":
		err = cardSvc.AssignSprint(r.Context(), req.ID, req.SprintID)
	case req.EpicID != "":
		err = cardSvc.AssignEpic(r.Context(), req.ID, req.EpicID)
	default:
		httputil.WriteError(w, http.StatusBadRequest, "one of agent, sprint_id, epic_id is required")
		return
	}
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardCriteriaAdd(w http.ResponseWriter, r *http.Request) {
	var req cardCriterionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Description == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and description are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.AddCriterion(r.Context(), req.ID, req.Description); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	h.applyCriterionRuleRef(r.Context(), cardSvc, req.ID, req.RuleID)
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardCriteriaMeet(w http.ResponseWriter, r *http.Request) {
	var req cardCriterionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.MeetCriterion(r.Context(), req.ID, req.Index); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardGitState(w http.ResponseWriter, r *http.Request) {
	var req cardGitStateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Phase == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and phase are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.SetGitState(r.Context(), req.ID, kanban.GitPhase(req.Phase), req.Branch); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Priority    string `json:"priority"`
		WorkspaceID string `json:"workspace_id,omitempty"`
		cardOntologyReq
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.Update(r.Context(), req.ID, req.Title, req.Description, kanban.Priority(req.Priority)); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	h.applyCardOntologyRefs(r.Context(), cardSvc, req.ID, req.cardOntologyReq)
	if hint := designDecisionHint(req.Title, req.Description); hint != "" {

		httputil.WriteJSON(w, http.StatusOK, map[string]any{"updated": true, "kb_hint": hint})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)

}

func (h *KanbanHandlers) handleCardDelete(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.Delete(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardAssignSprint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		SprintID    string `json:"sprint_id"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.SprintID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and sprint_id are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.AssignSprint(r.Context(), req.ID, req.SprintID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	resp := cardAssignSprintResp{
		CardID:   req.ID,
		SprintID: req.SprintID,
	}
	if sp, err := h.sprintsRepo(r).GetSprint(r.Context(), req.SprintID); err == nil && sp.Goal != "" {
		if card, err := h.cardsReaderForReq(r, "").GetCard(r.Context(), req.ID); err == nil {
			score := jaccardSimilarity(card.Title+" "+card.Description, sp.Goal)
			resp.AlignmentScore = score
			if score < 0.2 {
				resp.AlignmentWarning = "Card may not align with sprint goal: " + sp.Goal
			}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

var nonWordRE = regexp.MustCompile(`[^a-z0-9]+`)

func jaccardSimilarity(a, b string) float64 {
	setA := tokenSet(a)
	setB := tokenSet(b)
	if len(setA) == 0 && len(setB) == 0 {
		return 0.0
	}
	intersection := 0
	for tok := range setA {
		if setB[tok] {
			intersection++
		}
	}
	union := len(setA) + len(setB) - intersection
	if union == 0 {
		return 0.0
	}
	return float64(intersection) / float64(union)
}

func tokenSet(s string) map[string]bool {
	tokens := nonWordRE.Split(strings.ToLower(s), -1)
	set := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		if t != "" {
			set[t] = true
		}
	}
	return set
}

func (h *KanbanHandlers) handleCardAssignEpic(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		EpicID      string `json:"epic_id"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.EpicID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and epic_id are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.AssignEpic(r.Context(), req.ID, req.EpicID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardScopeDoc(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Path        string `json:"path"`
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and path are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.ScopeDoc(r.Context(), req.ID, req.Path); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardClose(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.Close(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}

	if h.d.Distiller == nil {
		httputil.WriteJSON(w, http.StatusOK, true)
		return
	}
	draft, err := h.d.Distiller.Distill(r.Context(), req.ID, req.WorkspaceID)
	if err != nil {
		slog.Warn("kb_distillation: failed, card closed without draft", "card_id", req.ID, "err", err)
	}
	resp := map[string]any{"card_closed": true}
	if draft != nil {
		resp["distillation_draft"] = draft
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
