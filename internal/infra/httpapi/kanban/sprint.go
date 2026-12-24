package kbhttp

import (
	"fmt"
	"net/http"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	kbkbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerSprint attaches sprint endpoints to mux.
func (h *KanbanHandlers) registerSprint(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.sprint-create", h.handleSprintCreate)
	mux.HandleFunc("POST /tools/kanban.sprint-get", h.handleSprintGet)
	mux.HandleFunc("POST /tools/kanban.sprint-activate", shape.Mutation(h.handleSprintActivate, h.sprintReceipt))
	mux.HandleFunc("POST /tools/kanban.sprint-close", shape.Mutation(h.handleSprintClose, h.sprintReceipt))
	mux.HandleFunc("POST /tools/kanban.sprint-cancel", h.handleSprintCancel)
	mux.HandleFunc("POST /tools/kanban.sprint-list", h.handleSprintList)
	mux.HandleFunc("POST /tools/kanban.sprint-backlog", h.handleSprintBacklog)
	mux.HandleFunc("POST /tools/kanban.sprint-update", h.handleSprintUpdate)
	mux.HandleFunc("POST /tools/kanban.sprint-swap", h.handleSprintSwap)
	mux.HandleFunc("POST /tools/kanban.sprint-fork", h.handleSprintFork)
	mux.HandleFunc("POST /tools/kanban.sprint-invariant-add", h.handleSprintInvariantAdd)
	mux.HandleFunc("POST /tools/kanban.sprint-invariant-remove", h.handleSprintInvariantRemove)
	mux.HandleFunc("POST /tools/kanban.sprint-replan", h.handleSprintReplan)
	mux.HandleFunc("POST /tools/kanban.sprint-metrics", h.handleSprintMetrics)
	mux.HandleFunc("POST /tools/kanban.sprint-orphan-scan", h.handleSprintOrphanScan)
}

// ---------------------------------------------------------------------------
// Sprint handlers
// ---------------------------------------------------------------------------

type sprintCreateReq struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Goal            string `json:"goal"`
	VelocityPlanned int    `json:"velocity_planned"`
	WorkspaceID     string `json:"workspace_id,omitempty"`
}

func (h *KanbanHandlers) handleSprintCreate(w http.ResponseWriter, r *http.Request) {
	var req sprintCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and name are required")
		return
	}
	if req.Goal == "" {
		httputil.WriteError(w, http.StatusBadRequest, "goal is required: sprint must have a value delivery goal")
		return
	}
	ws, ok := h.requireWS(r, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id obrigatorio")
		return
	}
	s, err := h.sprintSvcFor(ws).Create(r.Context(), req.ID, req.Name, req.Goal, req.VelocityPlanned)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": s.ID})
}

func (h *KanbanHandlers) handleSprintGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Format string `json:"format"`
		IfRev  string `json:"if_rev"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	format, ok := readFormat(w, r, req.Format, req.IfRev)
	if !ok {
		return
	}
	sp, err := h.sprintSvc(r).Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	if req.IfRev != "" || format == shape.FormatBrief {
		rev, done := revOrUnchanged(w, sp, req.IfRev)
		if done {
			return
		}
		if format == shape.FormatBrief {
			httputil.WriteJSON(w, http.StatusOK, sprintBrief{ID: sp.ID, Name: sp.Name, Status: string(sp.Status), Rev: rev})
			return
		}
	}
	httputil.WriteJSON(w, http.StatusOK, sp)
}

func (h *KanbanHandlers) handleSprintActivate(w http.ResponseWriter, r *http.Request) {
	h.byID(w, r, h.sprintSvc(r).Activate)
}

// sprintCostDTO is the sprint's accumulated AI cost in the close report (CD-736).
type sprintCostDTO struct {
	CostUSD        float64 `json:"costUsd"`
	CostUSDDisplay string  `json:"costUsdDisplay"`
	TotalTokens    int64   `json:"totalTokens"`
	RecordCount    int64   `json:"recordCount"`
}

// sprintCloseResp is the combined sprint-close report (CD-736).
type sprintCloseResp struct {
	OK                    bool                           `json:"ok"`
	Performance           *kbapp.SprintMetrics           `json:"performance,omitempty"`
	Cost                  *sprintCostDTO                 `json:"cost,omitempty"`
	KBSummary             *kbkbapp.SprintKBSummary       `json:"kb_summary,omitempty"`
	CommunitySummaryDraft *kbkbapp.CommunitySummaryDraft `json:"community_summary_draft,omitempty"`
	// EscalationCandidates is the count of KB entries surfaced to a human via
	// qa_ask this close (CD-KB-ORACLE-AUTOESCALATE) — 0 or omitted means none
	// qualified, never that the scan didn't run.
	EscalationCandidates int `json:"escalation_candidates,omitempty"`
}

func (h *KanbanHandlers) handleSprintClose(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	svc := h.sprintSvc(r)
	if err := svc.Close(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	resp := sprintCloseResp{OK: true}
	if m, err := svc.Metrics(r.Context(), req.ID); err == nil {
		resp.Performance = &m
	}
	if h.d.SprintCost != nil {
		if info, ok := h.d.SprintCost.SprintCost(r.Context(), req.ID); ok {
			resp.Cost = &sprintCostDTO{
				CostUSD:        info.CostUSD,
				CostUSDDisplay: fmt.Sprintf("US$ %.2f", info.CostUSD),
				TotalTokens:    info.TotalTokens,
				RecordCount:    info.RecordCount,
			}
		}
	}
	if h.d.KBAggregator != nil {
		wsID := h.d.WorkspaceID
		if r.Header.Get("X-Ukar-Workspace") != "" {
			wsID = r.Header.Get("X-Ukar-Workspace")
		}
		if summary, aggErr := h.d.KBAggregator.Summarize(r.Context(), req.ID, wsID); aggErr == nil && summary != nil {
			resp.KBSummary = summary
		}
	}
	if h.d.SummaryGen != nil && resp.KBSummary != nil && h.d.SummaryGen.ShouldGenerate(len(resp.KBSummary.Entries)) {
		wsID := h.d.WorkspaceID
		if r.Header.Get("X-Ukar-Workspace") != "" {
			wsID = r.Header.Get("X-Ukar-Workspace")
		}
		if draft, err := h.d.SummaryGen.Generate(r.Context(), req.ID, wsID, resp.KBSummary.Entries); err == nil && draft != nil {
			resp.CommunitySummaryDraft = draft
		}
	}
	h.surfaceEscalationCandidates(r, req.ID, &resp)
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// surfaceEscalationCandidates runs the CD-KB-ORACLE-AUTOESCALATE scan at the
// SAME sprint-close point as KBCommunitySummaryService above and, when it
// finds ≥1 candidate, asks a human via sessionqa (QAAsker) to review them.
// It NEVER calls workspace.kb-oracle-escalate itself — that stays a separate,
// explicit, human-approved call. nil EscalationScanFactory/QAAsker or a scan
// error silently no-ops (fail-open: this is a nudge, not part of the close).
func (h *KanbanHandlers) surfaceEscalationCandidates(r *http.Request, sprintID string, resp *sprintCloseResp) {
	if h.d.EscalationScanFactory == nil || h.d.QAAsker == nil {
		return
	}
	wsID := h.d.WorkspaceID
	if r.Header.Get("X-Ukar-Workspace") != "" {
		wsID = r.Header.Get("X-Ukar-Workspace")
	}
	candidates, err := h.d.EscalationScanFactory(wsID).Scan(r.Context(), wsID)
	if err != nil || len(candidates) == 0 {
		return
	}
	resp.EscalationCandidates = len(candidates)
	_, _ = h.d.QAAsker.Ask(r.Context(), sessionqa.AskCmd{
		Channel:     "kb-oracle-escalation",
		Slug:        "sprint-close-" + sprintID,
		Question:    buildEscalationQuestion(sprintID, candidates),
		TargetAgent: "human-reviewer",
		AskedBy:     "kanban.sprint-close",
	})
}

func buildEscalationQuestion(sprintID string, candidates []kbkbapp.EscalationCandidate) string {
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		ids = append(ids, c.KBID)
	}
	q := fmt.Sprintf("%d KB entries do sprint %s passaram no gate de escalação oracle (confidence>=0.80, success_count>=2) e ainda não foram escaladas: %s. Rode workspace.kb-oracle-escalate pra cada uma, se aprovado.",
		len(candidates), sprintID, strings.Join(ids, ", "))
	const maxLen = 500
	if len(q) > maxLen {
		q = q[:maxLen-1] + "…"
	}
	return q
}

func (h *KanbanHandlers) handleSprintCancel(w http.ResponseWriter, r *http.Request) {
	h.byID(w, r, h.sprintSvc(r).Cancel)
}

// sprintBacklogItem is the slim card stub returned by kanban.sprint-backlog.
type sprintBacklogItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

func (h *KanbanHandlers) handleSprintBacklog(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	cards, err := h.sprintSvc(r).Backlog(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	items := make([]sprintBacklogItem, len(cards))
	for i, c := range cards {
		items[i] = sprintBacklogItem{ID: c.ID, Title: c.Title, State: string(c.Status)}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

// sprintSummary is the slim projection returned by kanban.sprint-list (CD-675).
type sprintSummary struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	VelocityPlanned int    `json:"velocity_planned"`
	VelocityActual  int    `json:"velocity_actual"`
}

// sprintListReq is intentionally all-optional: a bare `{}` body (the only
// shape older callers — scripts/hooks/ukar-session-context.js,
// scripts/recipes/board-summary.js — ever send) keeps returning a bare array
// unchanged (CD-WEB-SPRINTS-PAGE-FILTER-REDESIGN). Only requesting a status
// filter and/or pagination switches the response to the {items,total} shape.
type sprintListReq struct {
	Status string `json:"status"`
	Q      string `json:"q"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Format string `json:"format"`
	Cursor string `json:"cursor"`
}

func (h *KanbanHandlers) handleSprintList(w http.ResponseWriter, r *http.Request) {
	var req sprintListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	brief, ok := briefFormat(w, r, req.Format)
	if !ok {
		return
	}
	if brief {
		h.writeSprintListBrief(w, r, req)
		return
	}

	if req.Status == "" && req.Q == "" && req.Limit <= 0 && req.Offset <= 0 {
		list, err := h.sprintsRepo(r).ListSprints(r.Context())
		if err != nil {
			httputil.WriteError(w, kanbanErr(err), err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, toSprintSummaries(list))
		return
	}

	list, total, err := h.sprintsRepo(r).ListSprintsFiltered(r.Context(), kanban.SprintStatus(req.Status), req.Q, req.Limit, req.Offset)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"items": toSprintSummaries(list), "total": total})
}

func toSprintSummaries(list []kanban.Sprint) []sprintSummary {
	out := make([]sprintSummary, len(list))
	for i, s := range list {
		out[i] = sprintSummary{ID: s.ID, Name: s.Name, Status: string(s.Status), VelocityPlanned: s.VelocityPlanned, VelocityActual: s.VelocityActual}
	}
	return out
}

type sprintUpdateReq struct {
	ID              string  `json:"id"`
	Name            *string `json:"name"`
	Goal            *string `json:"goal"`
	VelocityPlanned *int    `json:"velocity_planned"`
}

func (h *KanbanHandlers) handleSprintUpdate(w http.ResponseWriter, r *http.Request) {
	var req sprintUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.sprintSvc(r).Update(r.Context(), req.ID, req.Name, req.Goal, req.VelocityPlanned); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type sprintSwapReq struct {
	SprintID     string `json:"sprint_id"`
	RemoveCardID string `json:"remove_card_id"`
	AddCardID    string `json:"add_card_id"`
	Reason       string `json:"reason"`
}

func (h *KanbanHandlers) handleSprintSwap(w http.ResponseWriter, r *http.Request) {
	var req sprintSwapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SprintID == "" || req.RemoveCardID == "" || req.AddCardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sprint_id, remove_card_id and add_card_id are required")
		return
	}
	if err := h.sprintSvc(r).Swap(r.Context(), req.SprintID, req.RemoveCardID, req.AddCardID, req.Reason); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type sprintForkReq struct {
	SprintID      string `json:"sprint_id"`
	CloneID       string `json:"clone_id"`
	CloneGoal     string `json:"clone_goal"`
	EmergencyID   string `json:"emergency_id"`
	EmergencyGoal string `json:"emergency_goal"`
}

func (h *KanbanHandlers) handleSprintFork(w http.ResponseWriter, r *http.Request) {
	var req sprintForkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SprintID == "" || req.CloneID == "" || req.EmergencyID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sprint_id, clone_id and emergency_id are required")
		return
	}
	result, err := h.sprintSvc(r).Fork(r.Context(), req.SprintID, req.CloneID, req.CloneGoal, req.EmergencyID, req.EmergencyGoal)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type sprintInvariantReq struct {
	SprintID  string `json:"sprint_id"`
	Invariant string `json:"invariant"`
}

func (h *KanbanHandlers) handleSprintInvariantAdd(w http.ResponseWriter, r *http.Request) {
	var req sprintInvariantReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SprintID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sprint_id is required")
		return
	}
	if err := h.sprintSvc(r).AddInvariant(r.Context(), req.SprintID, req.Invariant); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *KanbanHandlers) handleSprintInvariantRemove(w http.ResponseWriter, r *http.Request) {
	var req sprintInvariantReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SprintID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sprint_id is required")
		return
	}
	if err := h.sprintSvc(r).RemoveInvariant(r.Context(), req.SprintID, req.Invariant); err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type sprintReplanReq struct {
	ID string `json:"id"`
}

func (h *KanbanHandlers) handleSprintReplan(w http.ResponseWriter, r *http.Request) {
	var req sprintReplanReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	result, err := h.sprintSvc(r).Replan(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// handleSprintOrphanScan runs CD-SPRINT-ORPHAN-SENTINEL's scan: reassigns any
// card whose sprint_id no longer resolves to a real sprint (kb_cards has no
// FK on that column) to the SP-ORPHAN sentinel, creating it on demand. No
// request body — scoped entirely by the request's workspace.
func (h *KanbanHandlers) handleSprintOrphanScan(w http.ResponseWriter, r *http.Request) {
	svc := h.sprintOrphanSvc(r)
	if svc == nil {
		httputil.WriteError(w, http.StatusBadRequest, "sprint-orphan-scan is not wired for this server")
		return
	}
	reassigned, err := svc.ScanAndReassign(r.Context())
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"reassigned_card_ids": reassigned, "count": len(reassigned)})
}
