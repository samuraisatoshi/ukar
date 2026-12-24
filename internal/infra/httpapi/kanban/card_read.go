package kbhttp

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerCardRead attaches card read and field-ops endpoints to mux.
func (h *KanbanHandlers) registerCardRead(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.card-get", h.handleCardGet)
	mux.HandleFunc("POST /tools/kanban.card-list", h.handleCardList)
	mux.HandleFunc("POST /tools/kanban.card-brief", h.handleCardBrief)
	// Field ops (CD-101).
	mux.HandleFunc("POST /tools/kanban.card-field-get", h.handleCardFieldGet)
	mux.HandleFunc("POST /tools/kanban.card-field-set", shape.Mutation(h.handleCardFieldSet, h.cardReceipt))
	mux.HandleFunc("POST /tools/kanban.card-array-op", shape.Mutation(h.handleCardArrayOp, h.cardReceipt))
	// Lens projection (CD-116).
	mux.HandleFunc("POST /tools/kanban.card-transpile", h.handleCardTranspile)
}

// ---------------------------------------------------------------------------
// Card read handlers
// ---------------------------------------------------------------------------

// cardGetLegacyFormats are the format values card-get had before the wire contract.
var cardGetLegacyFormats = []string{"text"}

func (h *KanbanHandlers) handleCardGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Format      string `json:"format"`
		Full        bool   `json:"full"`
		WorkspaceID string `json:"workspace_id"`
		IfRev       string `json:"if_rev"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	format, ok := readFormat(w, r, req.Format, req.IfRev, cardGetLegacyFormats...)
	if !ok {
		return
	}
	wsID := req.WorkspaceID
	if wsID == "" {
		wsID = h.effectiveWS(r)
	} else {
		wsID = h.canonicalizeWS(r.Context(), wsID)
	}
	c, err := h.cardsReaderFor(wsID).GetCard(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	rev := ""
	if req.IfRev != "" || format == shape.FormatBrief {
		var done bool
		if rev, done = revOrUnchanged(w, c, req.IfRev); done {
			return
		}
	}
	switch {
	case format == "text":
		httputil.WriteJSON(w, http.StatusOK, map[string]string{"text": cardText(c)})
	case format == shape.FormatBrief:
		httputil.WriteJSON(w, http.StatusOK, toCardBrief(c, rev))
	case req.Full:
		httputil.WriteJSON(w, http.StatusOK, toFullCard(c))
	default:
		httputil.WriteJSON(w, http.StatusOK, toSlimCard(c))
	}
}

func cardText(c kanban.Card) string {
	met := 0
	for _, cr := range c.Criteria {
		if cr.Met {
			met++
		}
	}
	return fmt.Sprintf("%s [%s] %s\n%s\nEpic: %s | Sprint: %s | Agent: %s\nAC: %d/%d met",
		c.ID, c.Status, c.Priority, c.Title,
		strOr(c.EpicID, "none"), strOr(c.SprintID, "none"), strOr(c.Agent, "unassigned"),
		met, len(c.Criteria))
}

func strOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func (h *KanbanHandlers) handleCardList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status      string `json:"status"`
		EpicID      string `json:"epic_id"`
		SprintID    string `json:"sprint_id"`
		IncludeDone bool   `json:"include_done"`
		WorkspaceID string `json:"workspace_id"`
		Limit       int    `json:"limit"`
		Format      string `json:"format"`
		Cursor      string `json:"cursor"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	brief, ok := briefFormat(w, r, req.Format)
	if !ok {
		return
	}
	f := kanban.CardFilter{
		Status:      kanban.CardStatus(req.Status),
		EpicID:      req.EpicID,
		SprintID:    req.SprintID,
		IncludeDone: req.IncludeDone,
		WorkspaceID: req.WorkspaceID,
		Limit:       req.Limit,
	}
	if brief {
		f.Limit = 0 // brief pages itself and reports the total
	}
	if f.WorkspaceID == "" {
		f.WorkspaceID = h.effectiveWS(r)
	} else {
		f.WorkspaceID = h.canonicalizeWS(r.Context(), f.WorkspaceID)
	}
	lister := h.d.Card.List
	if f.WorkspaceID != "" && !strings.EqualFold(f.WorkspaceID, h.d.WorkspaceID) && h.d.CardFactory != nil {
		lister = h.d.CardFactory(f.WorkspaceID).List
	}
	cards, err := lister(r.Context(), f)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	if brief {
		writePage(w, cardRows(cards), req.Limit, req.Cursor)
		return
	}
	excludedDoneDiscarded := false
	if !f.IncludeDone {
		probe := f
		probe.IncludeDone = true
		probe.Limit = 1
		for _, terminal := range []kanban.CardStatus{kanban.StatusDone, kanban.StatusDiscarded} {
			probe.Status = terminal
			hits, perr := lister(r.Context(), probe)
			if perr == nil && len(hits) > 0 {
				excludedDoneDiscarded = true
				break
			}
		}
	}
	summaries := make([]cardSummary, len(cards))
	for i, c := range cards {
		summaries[i] = cardSummary{
			ID:       c.ID,
			Title:    c.Title,
			Status:   string(c.Status),
			Priority: string(c.Priority),
			SprintID: c.SprintID,
			EpicID:   c.EpicID,
			Agent:    c.Agent,
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"cards":                   summaries,
		"total":                   len(summaries),
		"excluded_done_discarded": excludedDoneDiscarded,
	})
}

func (h *KanbanHandlers) handleCardBrief(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	c, err := cardSvc.Brief(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"text": cardText(c)})
}

// ---------------------------------------------------------------------------
// Field ops (CD-101)
// ---------------------------------------------------------------------------

type cardFieldGetReq struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

type cardFieldGetResp struct {
	Key   string      `json:"key"`
	Value interface{} `json:"value"`
}

type cardFieldSetReq struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

type cardArrayOpReq struct {
	ID          string `json:"id"`
	Array       string `json:"array"`
	Op          string `json:"op"`
	Value       string `json:"value,omitempty"`
	Index       int    `json:"index,omitempty"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *KanbanHandlers) handleCardFieldGet(w http.ResponseWriter, r *http.Request) {
	var req cardFieldGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and key are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	val, err := cardSvc.FieldGet(r.Context(), req.ID, req.Key)
	if err != nil {
		httputil.WriteError(w, fieldOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, cardFieldGetResp{Key: req.Key, Value: val})
}

func (h *KanbanHandlers) handleCardFieldSet(w http.ResponseWriter, r *http.Request) {
	var req cardFieldSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and key are required")
		return
	}
	if !kanban.IsWritablePath(req.Key) {
		httputil.WriteError(w, http.StatusBadRequest, "field is not writable: "+req.Key)
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.FieldSet(r.Context(), req.ID, req.Key, req.Value); err != nil {
		httputil.WriteError(w, fieldOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleCardArrayOp(w http.ResponseWriter, r *http.Request) {
	var req cardArrayOpReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Array == "" || req.Op == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id, array and op are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	if err := cardSvc.ArrayOp(r.Context(), req.ID, req.Array, req.Op, req.Value, req.Index); err != nil {
		httputil.WriteError(w, fieldOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func fieldOpsErr(err error) int {
	switch {
	case errors.Is(err, kanban.ErrFieldNotWritable),
		errors.Is(err, kanban.ErrFieldNotFound),
		errors.Is(err, kanban.ErrInvalidFieldPath),
		errors.Is(err, kanban.ErrArrayNotSupported),
		errors.Is(err, kanban.ErrInvalidArrayOp),
		errors.Is(err, kanban.ErrIndexOutOfRange),
		errors.Is(err, kanban.ErrUnknownLens):
		return http.StatusBadRequest
	default:
		return kanbanErr(err)
	}
}

// ---------------------------------------------------------------------------
// Lens projection (CD-116)
// ---------------------------------------------------------------------------

type cardTranspileReq struct {
	ID          string `json:"id"`
	Lens        string `json:"lens"`
	ExpandRefs  bool   `json:"expand_refs"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *KanbanHandlers) handleCardTranspile(w http.ResponseWriter, r *http.Request) {
	var req cardTranspileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Lens == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and lens are required")
		return
	}
	cardSvc := h.cardSvcFor(r, req.WorkspaceID)
	view, err := cardSvc.Transpile(r.Context(), req.ID, req.Lens, req.ExpandRefs)
	if err != nil {
		httputil.WriteError(w, fieldOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, view)
}
