package swarmhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OrgLanderHandlers exposes claim-first ownership and single-writer Lander endpoints.
type OrgLanderHandlers struct {
	svc       *swarmapp.OrgLanderService
	actorInfo func(r *http.Request) (actor string, isAdmin bool)
}

// NewOrgLanderHandlers constructs OrgLanderHandlers for svc.
func NewOrgLanderHandlers(svc *swarmapp.OrgLanderService) *OrgLanderHandlers {
	return &OrgLanderHandlers{svc: svc}
}

// WithActorInfoResolver injects verified actor/admin resolution from cmd/ukar-core (archtest R4).
func (h *OrgLanderHandlers) WithActorInfoResolver(fn func(r *http.Request) (actor string, isAdmin bool)) *OrgLanderHandlers {
	h.actorInfo = fn
	return h
}

// Register wires all 6 Org-Chart & Lander HTTP endpoints on mux.
func (h *OrgLanderHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/swarm.claim", h.handleClaim)
	mux.HandleFunc("POST /tools/swarm.release", h.handleRelease)
	mux.HandleFunc("POST /tools/swarm.land-submit", h.handleLandSubmit)
	mux.HandleFunc("POST /tools/swarm.land-claim", h.handleLandClaim)
	mux.HandleFunc("POST /tools/swarm.land-finish", h.handleLandFinish)
	mux.HandleFunc("POST /tools/swarm.land-status", h.handleLandStatus)
	mux.HandleFunc("GET /tools/swarm.land-status", h.handleLandStatus)
	mux.HandleFunc("POST /tools/swarm.claims-list", h.handleClaimsList)
	mux.HandleFunc("GET /tools/swarm.claims-list", h.handleClaimsList)
}

func (h *OrgLanderHandlers) resolveActor(r *http.Request, fallback string) (string, bool) {
	if h.actorInfo != nil {
		if actor, isAdmin := h.actorInfo(r); strings.TrimSpace(actor) != "" {
			return strings.TrimSpace(actor), isAdmin
		}
	}
	return strings.TrimSpace(fallback), false
}

func resolveLanderWS(w http.ResponseWriter, r *http.Request, bodyWS string) (string, bool) {
	hWS := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	bWS := strings.TrimSpace(bodyWS)
	if hWS != "" && bWS != "" && !strings.EqualFold(hWS, bWS) {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("cross-workspace mismatch: body workspace_id %q does not match X-Ukar-Workspace %q", bWS, hWS))
		return "", false
	}
	if hWS != "" {
		return hWS, true
	}
	if bWS != "" {
		return bWS, true
	}
	httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
	return "", false
}

func orgLanderErrStatus(err error) int {
	switch {
	case errors.Is(err, swarm.ErrCardAlreadyClaimed), errors.Is(err, swarm.ErrLandingSlotBusy):
		return http.StatusConflict
	case errors.Is(err, swarm.ErrLanderRoleRequired), errors.Is(err, swarm.ErrClaimNotOwned):
		return http.StatusForbidden
	case errors.Is(err, swarm.ErrLandingGatesFailed), errors.Is(err, swarm.ErrPerfBenchmarkRequired), errors.Is(err, swarm.ErrInvalidLandingTransition):
		return http.StatusUnprocessableEntity
	case errors.Is(err, swarm.ErrLandingNotFound):
		return http.StatusNotFound
	case errors.Is(err, swarm.ErrInvalidOrgRole):
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

func (h *OrgLanderHandlers) handleClaim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		CardID      string `json:"card_id"`
		Actor       string `json:"actor"`
		OrgRole     string `json:"org_role"`
		TTLMinutes  int    `json:"ttl_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	wsID, ok := resolveLanderWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	actor, _ := h.resolveActor(r, req.Actor)
	if strings.TrimSpace(req.Actor) != "" {
		actor = strings.TrimSpace(req.Actor)
	}
	ttl := time.Duration(req.TTLMinutes) * time.Minute
	claim, err := h.svc.Claim(r.Context(), swarmapp.ClaimInput{
		WorkspaceID: wsID, CardID: req.CardID, Actor: actor, OrgRole: req.OrgRole, TTL: ttl,
	})
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, claim)
}

func (h *OrgLanderHandlers) handleRelease(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		CardID      string `json:"card_id"`
		Actor       string `json:"actor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	wsID, ok := resolveLanderWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	actor, isAdmin := h.resolveActor(r, req.Actor)
	if strings.TrimSpace(req.Actor) != "" && !isAdmin {
		actor = strings.TrimSpace(req.Actor)
	}
	if err := h.svc.Release(r.Context(), wsID, req.CardID, actor, isAdmin); err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "card_id": req.CardID})
}

func (h *OrgLanderHandlers) handleLandSubmit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		CardID       string `json:"card_id"`
		SourceBranch string `json:"source_branch"`
		TargetBranch string `json:"target_branch"`
		RequestedBy  string `json:"requested_by"`
		ClaimedRole  string `json:"claimed_role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	wsID, ok := resolveLanderWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	actor, _ := h.resolveActor(r, req.RequestedBy)
	if strings.TrimSpace(req.RequestedBy) != "" {
		actor = strings.TrimSpace(req.RequestedBy)
	}
	item, err := h.svc.SubmitLanding(r.Context(), swarmapp.SubmitLandingInput{
		WorkspaceID: wsID, CardID: req.CardID, SourceBranch: req.SourceBranch,
		TargetBranch: req.TargetBranch, RequestedBy: actor, ClaimedRole: req.ClaimedRole,
	})
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, item)
}

func (h *OrgLanderHandlers) handleLandClaim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		TargetBranch string `json:"target_branch"`
		LanderID     string `json:"lander_id"`
		ActorRole    string `json:"actor_role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	wsID, ok := resolveLanderWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	actor, _ := h.resolveActor(r, req.LanderID)
	if strings.TrimSpace(req.LanderID) != "" {
		actor = strings.TrimSpace(req.LanderID)
	}
	item, err := h.svc.ClaimNextLanding(r.Context(), wsID, req.TargetBranch, actor, req.ActorRole)
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, item)
}

func (h *OrgLanderHandlers) handleLandFinish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string                   `json:"workspace_id"`
		LandingID   string                   `json:"landing_id"`
		LanderID    string                   `json:"lander_id"`
		ActorRole   string                   `json:"actor_role"`
		Action      string                   `json:"action"`
		Gates       swarm.LandingGateSummary `json:"gates"`
		Reason      string                   `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	wsID, ok := resolveLanderWS(w, r, req.WorkspaceID)
	if !ok {
		return
	}
	actor, _ := h.resolveActor(r, req.LanderID)
	if strings.TrimSpace(req.LanderID) != "" {
		actor = strings.TrimSpace(req.LanderID)
	}
	item, err := h.svc.FinishLanding(r.Context(), swarmapp.FinishLandingInput{
		WorkspaceID: wsID, LandingID: req.LandingID, LanderID: actor,
		ActorRole: req.ActorRole, Action: req.Action, Gates: req.Gates, Reason: req.Reason,
	})
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, item)
}

func (h *OrgLanderHandlers) handleLandStatus(w http.ResponseWriter, r *http.Request) {
	var bodyWS, target, status string
	if r.Method == http.MethodPost {
		var req struct {
			WorkspaceID  string `json:"workspace_id"`
			TargetBranch string `json:"target_branch"`
			Status       string `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		bodyWS, target, status = req.WorkspaceID, req.TargetBranch, req.Status
	} else {
		q := r.URL.Query()
		bodyWS, target, status = q.Get("workspace_id"), q.Get("target_branch"), q.Get("status")
	}
	wsID, ok := resolveLanderWS(w, r, bodyWS)
	if !ok {
		return
	}
	items, err := h.svc.ListLandings(r.Context(), wsID, target, status)
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (h *OrgLanderHandlers) handleClaimsList(w http.ResponseWriter, r *http.Request) {
	var bodyWS string
	if r.Method == http.MethodPost {
		var req struct {
			WorkspaceID string `json:"workspace_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		bodyWS = req.WorkspaceID
	} else {
		bodyWS = r.URL.Query().Get("workspace_id")
	}
	wsID, ok := resolveLanderWS(w, r, bodyWS)
	if !ok {
		return
	}
	items, err := h.svc.ListClaims(r.Context(), wsID)
	if err != nil {
		httputil.WriteError(w, orgLanderErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}
