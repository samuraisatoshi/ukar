package obshttp

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

// TokenMetricsSvc is the domain surface consumed by token-metrics HTTP handlers.
type TokenMetricsSvc interface {
	Record(ctx context.Context, cmd tokenmetrics.RecordCmd) (tokenmetrics.TokenRecord, error)
	History(ctx context.Context, cmd tokenmetrics.HistoryCmd) ([]tokenmetrics.TokenRecord, error)
	AgentReport(ctx context.Context, cmd tokenmetrics.AgentReportCmd) ([]tokenmetrics.AgentReport, error)
	CardReport(ctx context.Context, cmd tokenmetrics.CardReportCmd) ([]tokenmetrics.CardReport, error)
	EpicReport(ctx context.Context, cmd tokenmetrics.EpicReportCmd) (tokenmetrics.EpicReport, error)
	SprintReport(ctx context.Context, cmd tokenmetrics.SprintReportCmd) ([]tokenmetrics.SprintReport, error)
	Summary(ctx context.Context) (tokenmetrics.Summary, error)
}

// EpicCardResolver maps a kanban epic to its card IDs. Token records carry no
// epic_id (CD-735), so the epic→cards lookup is a kanban concern injected here.
type EpicCardResolver interface {
	CardIDsByEpic(ctx context.Context, epicID string) ([]string, error)
}

// TokenMetricsDeps bundles dependencies for TokenMetricsHandlers.
type TokenMetricsDeps struct {
	Svc       TokenMetricsSvc
	EpicCards EpicCardResolver // optional; required only for token.epic-report
}

// TokenMetricsHandlers dispatches /token-metrics/* requests.
type TokenMetricsHandlers struct{ d TokenMetricsDeps }

// NewTokenMetricsHandlers constructs TokenMetricsHandlers.
func NewTokenMetricsHandlers(d TokenMetricsDeps) *TokenMetricsHandlers {
	return &TokenMetricsHandlers{d: d}
}

// Register attaches every token-metrics endpoint to mux.
//
// Routes follow the canonical /tools/<tool-name> convention used by every other
// handler and by the MCP CoreClient (POST /tools/${name}). The MCP token.* tools
// forward to these exact paths; registering them under /token-metrics/* (the prior
// spelling) left token.* unreachable (404/405). See CD-670.
func (h *TokenMetricsHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/token.record", h.handleRecord)
	mux.HandleFunc("POST /tools/token.history", h.handleHistory)
	mux.HandleFunc("POST /tools/token.agent-report", h.handleAgentReport)
	mux.HandleFunc("POST /tools/token.card-report", h.handleCardReport)
	mux.HandleFunc("POST /tools/token.epic-report", h.handleEpicReport)
	mux.HandleFunc("POST /tools/token.sprint-report", h.handleSprintReport)
	mux.HandleFunc("POST /tools/token.summary", h.handleSummary)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type tmRecordReq struct {
	RequestID    string `json:"requestId"`
	AgentID      string `json:"agentId"`
	CardID       string `json:"cardId"`
	SprintID     string `json:"sprintId"`
	Model        string `json:"model"`
	Operation    string `json:"operation"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
}

type tmHistoryReq struct {
	AgentID  string `json:"agentId"`
	CardID   string `json:"cardId"`
	SprintID string `json:"sprintId"`
	Limit    int    `json:"limit"`
}

type tmAgentReportReq struct {
	AgentID  string `json:"agentId"`
	SprintID string `json:"sprintId"`
}

type tmCardReportReq struct {
	CardID string `json:"cardId"`
}

type tmEpicReportReq struct {
	EpicID string `json:"epicId"`
}

type tmSprintReportReq struct {
	SprintID  string  `json:"sprintId"`
	BudgetUSD float64 `json:"budgetUsd"`
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *TokenMetricsHandlers) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req tmRecordReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rec, err := h.d.Svc.Record(r.Context(), tokenmetrics.RecordCmd{
		RequestID:    req.RequestID,
		AgentID:      req.AgentID,
		CardID:       req.CardID,
		SprintID:     req.SprintID,
		Model:        req.Model,
		Operation:    tokenmetrics.Operation(req.Operation),
		InputTokens:  req.InputTokens,
		OutputTokens: req.OutputTokens,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *TokenMetricsHandlers) handleHistory(w http.ResponseWriter, r *http.Request) {
	var req tmHistoryReq
	if !decodeJSON(w, r, &req) {
		return
	}
	records, err := h.d.Svc.History(r.Context(), tokenmetrics.HistoryCmd{
		AgentID:  req.AgentID,
		CardID:   req.CardID,
		SprintID: req.SprintID,
		Limit:    req.Limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (h *TokenMetricsHandlers) handleAgentReport(w http.ResponseWriter, r *http.Request) {
	var req tmAgentReportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rows, err := h.d.Svc.AgentReport(r.Context(), tokenmetrics.AgentReportCmd{
		AgentID:  req.AgentID,
		SprintID: req.SprintID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h *TokenMetricsHandlers) handleCardReport(w http.ResponseWriter, r *http.Request) {
	var req tmCardReportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rows, err := h.d.Svc.CardReport(r.Context(), tokenmetrics.CardReportCmd{CardID: req.CardID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h *TokenMetricsHandlers) handleEpicReport(w http.ResponseWriter, r *http.Request) {
	var req tmEpicReportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.EpicID == "" {
		writeError(w, http.StatusBadRequest, "epicId is required")
		return
	}
	if h.d.EpicCards == nil {
		writeError(w, http.StatusInternalServerError, "epic resolution not configured")
		return
	}
	cardIDs, err := h.d.EpicCards.CardIDsByEpic(r.Context(), req.EpicID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	report, err := h.d.Svc.EpicReport(r.Context(), tokenmetrics.EpicReportCmd{EpicID: req.EpicID, CardIDs: cardIDs})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *TokenMetricsHandlers) handleSprintReport(w http.ResponseWriter, r *http.Request) {
	var req tmSprintReportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	rows, err := h.d.Svc.SprintReport(r.Context(), tokenmetrics.SprintReportCmd{SprintID: req.SprintID, BudgetUSD: req.BudgetUSD})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h *TokenMetricsHandlers) handleSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.d.Svc.Summary(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
