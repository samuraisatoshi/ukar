package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
)

// ContextEnricher appends structured context sections (checkpoints, notes, todos)
// to handoff content. Optional — nil means no enrichment.
type ContextEnricher interface {
	EnrichHandoff(ctx context.Context, sessionID, workspaceID string) string
}

// HandoffSvc is the domain surface consumed by HTTP handlers.
type HandoffSvc interface {
	Generate(sessionID, workspaceID, content string) (handoff.GenerateResult, error)
	Resume(id string) (handoff.ResumeResult, error)
	ResumeLatest(workspaceID string) (handoff.ResumeResult, error)
	LatestSummary(workspaceID string) (handoff.LatestSummaryResult, error)
}

// HandoffQuerySvc is the domain surface for handoff.query — answers a
// targeted question against a handoff's Content without returning it whole.
type HandoffQuerySvc interface {
	Query(ctx context.Context, handoffID, workspaceID, question string) (handoff.QueryResult, error)
}

// HandoffHandlers dispatches POST /tools/handoff.* requests.
type HandoffHandlers struct {
	svc         HandoffSvc
	workspaceID string // boot-time default; overridden per-request by X-Ukar-Workspace
	enricher    ContextEnricher
	querySvc    HandoffQuerySvc // optional — nil disables handoff.query
}

// SetContextEnricher injects an optional enricher that appends checkpoint/note/todo
// sections to handoff content at generate time.
func (h *HandoffHandlers) SetContextEnricher(e ContextEnricher) { h.enricher = e }

// SetQueryService injects the optional handoff.query service. nil (default)
// makes handoff.query respond 501.
func (h *HandoffHandlers) SetQueryService(q HandoffQuerySvc) { h.querySvc = q }

// effectiveWS returns the workspace bound to this request.
func (h *HandoffHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.workspaceID
}

// NewHandoffHandlers constructs HandoffHandlers.
// workspaceID is the boot-time default used when X-Ukar-Workspace header is absent.
func NewHandoffHandlers(svc HandoffSvc, workspaceID string) *HandoffHandlers {
	return &HandoffHandlers{svc: svc, workspaceID: workspaceID}
}

// Register attaches every handoff endpoint to mux.
func (h *HandoffHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/handoff.generate", h.handleGenerate)
	mux.HandleFunc("POST /tools/handoff.resume", h.handleResume)
	mux.HandleFunc("POST /tools/handoff.resume-latest", h.handleResumeLatest)
	mux.HandleFunc("POST /tools/handoff.latest-summary", h.handleLatestSummary)
	mux.HandleFunc("POST /tools/handoff.query", h.handleQuery)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type handoffGenerateReq struct {
	SessionID     string `json:"session_id"`
	Content       string `json:"content"`
	CollectState  bool   `json:"collect_state,omitempty"`
	WorkspaceRoot string `json:"workspace_root,omitempty"`
}

type handoffCollected struct {
	GitLog  string   `json:"git_log"`
	Pending []string `json:"pending"`
}

type handoffGenerateResp struct {
	handoff.GenerateResult
	WorkspaceID string            `json:"workspace_id,omitempty"`
	Collected   *handoffCollected `json:"collected,omitempty"`
}

type handoffResumeReq struct {
	ID string `json:"id"`
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *HandoffHandlers) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req handoffGenerateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.SessionID, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid session_id")
		return
	}
	if strings.TrimSpace(req.SessionID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}

	content := req.Content
	var collected *handoffCollected
	if req.CollectState {
		c, enriched := collectHandoffState(req.WorkspaceRoot, content)
		collected = c
		content = enriched
	}

	ws := h.effectiveWS(r)
	if h.enricher != nil && req.SessionID != "" {
		if section := h.enricher.EnrichHandoff(r.Context(), req.SessionID, ws); section != "" {
			content = content + "\n" + section
		}
	}
	result, err := h.svc.Generate(req.SessionID, ws, content)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, handoffGenerateResp{GenerateResult: result, WorkspaceID: ws, Collected: collected})
}

// collectHandoffState gathers git log and prepends a Collected State section.
func collectHandoffState(workspaceRoot, content string) (*handoffCollected, string) {
	gitLog := runGitLog(workspaceRoot)
	section := fmt.Sprintf("## Collected State\n\n### Git Log (last 10)\n```\n%s```\n\n### Pending (fetch separately)\n- board-wip via kanban.board-wip\n- domain-map-snapshot via domain-map.snapshot\n\n", gitLog)
	return &handoffCollected{
		GitLog:  gitLog,
		Pending: []string{"board-wip", "domain-map-snapshot"},
	}, section + content
}

func runGitLog(workspaceRoot string) string {
	args := []string{"log", "--oneline", "-10"}
	if workspaceRoot != "" {
		args = append([]string{"-C", workspaceRoot}, args...)
	}
	// #nosec G204 — workspaceRoot is caller-controlled, not user HTTP input
	out, err := exec.CommandContext(context.Background(), "git", args...).CombinedOutput()
	if err != nil {
		return fmt.Sprintf("(git log unavailable: %v)", err)
	}
	return string(out)
}

func (h *HandoffHandlers) handleResume(w http.ResponseWriter, r *http.Request) {
	var req handoffResumeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.ID, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	result, err := h.svc.Resume(req.ID)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type handoffResumeLatestReq struct {
	WorkspaceID string `json:"workspace_id"`
}

// handleResumeLatest resolves the most recent handoff for the request's workspace
// (durable pointer, scan fallback) and returns its full content — the workspace
// -scoped counterpart of handoff.resume that needs no handoff id. This is what a
// fresh session calls to restore context after a memory clear.
func (h *HandoffHandlers) handleResumeLatest(w http.ResponseWriter, r *http.Request) {
	var req handoffResumeLatestReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	wsID := req.WorkspaceID
	if wsID == "" {
		wsID = h.effectiveWS(r)
	}
	if strings.TrimSpace(wsID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	result, err := h.svc.ResumeLatest(wsID)
	if err != nil {
		if err == handoff.ErrNotFound {
			httputil.WriteError(w, http.StatusNotFound, "no handoff found for workspace")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type handoffLatestSummaryReq struct {
	WorkspaceID string `json:"workspace_id"`
}

func (h *HandoffHandlers) handleLatestSummary(w http.ResponseWriter, r *http.Request) {
	var req handoffLatestSummaryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	wsID := req.WorkspaceID
	if wsID == "" {
		wsID = h.effectiveWS(r)
	}
	if strings.TrimSpace(wsID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	result, err := h.svc.LatestSummary(wsID)
	if err != nil {
		if err == handoff.ErrNotFound {
			httputil.WriteError(w, http.StatusNotFound, "no handoff found for workspace")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type handoffQueryReq struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Question    string `json:"question"`
}

// handleQuery answers a targeted question against a handoff's Content —
// returning only the chunks relevant to the question, never the Content
// verbatim (RLM pattern; see handoff.QueryService for the mechanism).
func (h *HandoffHandlers) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req handoffQueryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.ID, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if strings.TrimSpace(req.Question) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "question is required")
		return
	}
	if h.querySvc == nil {
		httputil.WriteError(w, http.StatusNotImplemented, "handoff query is not configured")
		return
	}
	wsID := req.WorkspaceID
	if wsID == "" {
		wsID = h.effectiveWS(r)
	}
	result, err := h.querySvc.Query(r.Context(), req.ID, wsID, req.Question)
	if err != nil {
		if errors.Is(err, handoff.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "no handoff found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
