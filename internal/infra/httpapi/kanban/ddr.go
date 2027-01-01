package kbhttp

import (
	"errors"
	"net/http"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DDRHandlers exposes DDR lifecycle and policy operations as HTTP tool endpoints.
type DDRHandlers struct {
	svc              *kbapp.DDRService
	actorFromReq     func(*http.Request) string
	actorInfoFromReq func(*http.Request) (actorID, kind string, isAdmin bool)
}

// NewDDRHandlers wires a DDRHandlers from a DDRService.
func NewDDRHandlers(svc *kbapp.DDRService) *DDRHandlers {
	return &DDRHandlers{svc: svc}
}

// WithActorResolver attaches verified actor resolution for author/reviewer stamping.
func (h *DDRHandlers) WithActorResolver(fn func(*http.Request) string) *DDRHandlers {
	h.actorFromReq = fn
	return h
}

// WithActorInfoResolver attaches verified actor + kind + admin resolution.
func (h *DDRHandlers) WithActorInfoResolver(fn func(*http.Request) (actorID, kind string, isAdmin bool)) *DDRHandlers {
	h.actorInfoFromReq = fn
	return h
}

// Register attaches DDR endpoints to mux.
func (h *DDRHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ddr.record", h.handleRecord)
	mux.HandleFunc("POST /tools/ddr.review", h.handleReview)
	mux.HandleFunc("POST /tools/ddr.get", h.handleGet)
	mux.HandleFunc("POST /tools/ddr.list", h.handleList)
	mux.HandleFunc("POST /tools/ddr.policy-get", h.handlePolicyGet)
	mux.HandleFunc("POST /tools/ddr.policy-set", h.handlePolicySet)
}

func (h *DDRHandlers) verifiedActor(r *http.Request) (actorID string, kind string, isAdmin bool) {
	if h.actorInfoFromReq != nil {
		return h.actorInfoFromReq(r)
	}
	if h.actorFromReq != nil {
		if a := strings.TrimSpace(h.actorFromReq(r)); a != "" {
			return a, "agent", false
		}
	}
	// Requests without an agent API key or session secret originate from local human/admin callers.
	return "local-admin", "human", true
}

func ddrWorkspace(r *http.Request, bodyWS string) string {
	if ws := strings.TrimSpace(bodyWS); ws != "" {
		return ws
	}
	return strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
}

type ddrRecordReq struct {
	WorkspaceID          string   `json:"workspace_id"`
	ID                   string   `json:"id"`
	CardID               string   `json:"card_id"`
	Title                string   `json:"title"`
	Decision             string   `json:"decision"`
	AlternativesRejected []string `json:"alternatives_rejected"`
	Rationale            string   `json:"rationale"`
	Confidence           float64  `json:"confidence"`
	Reversibility        string   `json:"reversibility"`
	BlastRadius          string   `json:"blast_radius"`
	EvidenceRef          string   `json:"evidence_ref"`
	ForcedOverride       bool     `json:"forced_override"`
}

func (h *DDRHandlers) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req ddrRecordReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	author, _, _ := h.verifiedActor(r)
	alts := req.AlternativesRejected
	if alts == nil {
		alts = []string{}
	}
	d, err := h.svc.Record(r.Context(), kanban.DDR{
		ID:                   req.ID,
		WorkspaceID:          ws,
		CardID:               strings.TrimSpace(req.CardID),
		Title:                req.Title,
		Decision:             req.Decision,
		AlternativesRejected: alts,
		Rationale:            req.Rationale,
		Confidence:           req.Confidence,
		Reversibility:        kanban.DDRReversibility(strings.TrimSpace(req.Reversibility)),
		BlastRadius:          kanban.DDRBlastRadius(strings.TrimSpace(req.BlastRadius)),
		EvidenceRef:          strings.TrimSpace(req.EvidenceRef),
		ForcedOverride:       req.ForcedOverride,
		AuthorID:             author,
	})
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *DDRHandlers) handleReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		ID           string `json:"id"`
		Action       string `json:"action"`
		Note         string `json:"note"`
		SupersededBy string `json:"superseded_by"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if req.ID == "" || ws == "" || req.Action == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id, id, and action are required")
		return
	}
	reviewer, kind, _ := h.verifiedActor(r)
	d, err := h.svc.Review(r.Context(), kbapp.ReviewDDRInput{
		WorkspaceID:  ws,
		ID:           req.ID,
		Action:       req.Action,
		ReviewerID:   reviewer,
		ReviewerKind: kind,
		Note:         req.Note,
		SupersededBy: req.SupersededBy,
	})
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *DDRHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if req.ID == "" || ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and workspace_id are required")
		return
	}
	d, err := h.svc.Get(r.Context(), req.ID, ws)
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *DDRHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		CardID      string `json:"card_id"`
		Status      string `json:"status"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	ddrs, err := h.svc.ListFiltered(r.Context(), ws, req.CardID, req.Status)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ddrs == nil {
		ddrs = []kanban.DDR{}
	}
	httputil.WriteJSON(w, http.StatusOK, ddrs)
}

func (h *DDRHandlers) handlePolicyGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	p, err := h.svc.GetPolicy(r.Context(), ws)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"policy":            p,
		"policy_hash":       p.ComputeHash(),
		"rendered_markdown": p.RenderMarkdown(),
	})
}

func (h *DDRHandlers) handlePolicySet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string                    `json:"workspace_id"`
		Rules       []kanban.ReviewPolicyRule `json:"rules"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := ddrWorkspace(r, req.WorkspaceID)
	if ws == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	actor, _, isAdmin := h.verifiedActor(r)
	p, err := h.svc.SetPolicy(r.Context(), ws, actor, isAdmin, req.Rules)
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"policy":            p,
		"policy_hash":       p.ComputeHash(),
		"rendered_markdown": p.RenderMarkdown(),
	})
}

func ddrErr(err error) int {
	switch {
	case errors.Is(err, kanban.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, kanban.ErrDDRSelfReviewForbidden),
		errors.Is(err, kanban.ErrDDRHumanReviewRequired),
		errors.Is(err, kanban.ErrDDRPolicyAdminOnly):
		return http.StatusForbidden
	case errors.Is(err, kanban.ErrDDRContentTampered),
		errors.Is(err, kanban.ErrDDRInvalidTransition):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}
