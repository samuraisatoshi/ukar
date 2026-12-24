package wshttp

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
)

// QASvc is the domain surface consumed by session-qa HTTP handlers.
type QASvc interface {
	Ask(ctx context.Context, cmd sessionqa.AskCmd) (sessionqa.QAItem, error)
	Answer(ctx context.Context, cmd sessionqa.AnswerCmd) (sessionqa.QAItem, error)
	Decide(ctx context.Context, cmd sessionqa.DecideCmd) (sessionqa.QAItem, error)
	List(ctx context.Context, cmd sessionqa.ListCmd) ([]sessionqa.QAItem, error)
	Status(ctx context.Context, cmd sessionqa.StatusCmd) (sessionqa.QAItem, error)
}

// QADeps bundles dependencies for QAHandlers.
type QADeps struct {
	Svc             QASvc
	BootWorkspaceID string
	OnDecision      func(ctx context.Context, workspaceID string, item sessionqa.QAItem)
}

// QAHandlers dispatches POST /tools/qa_* requests.
type QAHandlers struct{ d QADeps }

// NewQAHandlers constructs QAHandlers.
func NewQAHandlers(d QADeps) *QAHandlers {
	return &QAHandlers{d: d}
}

// Register attaches every session-qa endpoint to mux.
func (h *QAHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/qa_ask", h.handleAsk)
	mux.HandleFunc("POST /tools/qa_answer", h.handleAnswer)
	mux.HandleFunc("POST /tools/qa_decide", h.handleDecide)
	mux.HandleFunc("POST /tools/qa_list", h.handleList)
	mux.HandleFunc("POST /tools/qa_status", h.handleStatus)
}

// ── Request DTOs ──────────────────────────────────────────────────────────────

type qaAskReq struct {
	Channel     string   `json:"channel"`
	Slug        string   `json:"slug"`
	Question    string   `json:"question"`
	TargetAgent string   `json:"target_agent"`
	AskedBy     string   `json:"asked_by"`
	FileRefs    []string `json:"file_refs"`
}

type qaAnswerReq struct {
	Channel    string   `json:"channel"`
	EntryID    string   `json:"entry_id"`
	Answer     string   `json:"answer"`
	AnsweredBy string   `json:"answered_by"`
	FileRefs   []string `json:"file_refs"`
}

type qaDecideReq struct {
	Channel   string   `json:"channel"`
	EntryID   string   `json:"entry_id"`
	Decision  string   `json:"decision"`
	DecidedBy string   `json:"decided_by"`
	FileRefs  []string `json:"file_refs"`
}

type qaListReq struct {
	Channel string `json:"channel"`
	Status  string `json:"status"`
}

type qaStatusReq struct {
	Channel string `json:"channel"`
	EntryID string `json:"entry_id"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *QAHandlers) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req qaAskReq
	if !decodeJSON(w, r, &req) {
		return
	}
	item, err := h.d.Svc.Ask(r.Context(), sessionqa.AskCmd{
		Channel:     req.Channel,
		Slug:        req.Slug,
		Question:    req.Question,
		TargetAgent: req.TargetAgent,
		AskedBy:     req.AskedBy,
		FileRefs:    req.FileRefs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *QAHandlers) handleAnswer(w http.ResponseWriter, r *http.Request) {
	var req qaAnswerReq
	if !decodeJSON(w, r, &req) {
		return
	}
	item, err := h.d.Svc.Answer(r.Context(), sessionqa.AnswerCmd{
		Channel:    req.Channel,
		EntryID:    req.EntryID,
		Answer:     req.Answer,
		AnsweredBy: req.AnsweredBy,
		FileRefs:   req.FileRefs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *QAHandlers) handleDecide(w http.ResponseWriter, r *http.Request) {
	var req qaDecideReq
	if !decodeJSON(w, r, &req) {
		return
	}
	item, err := h.d.Svc.Decide(r.Context(), sessionqa.DecideCmd{
		Channel:   req.Channel,
		EntryID:   req.EntryID,
		Decision:  req.Decision,
		DecidedBy: req.DecidedBy,
		FileRefs:  req.FileRefs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.d.OnDecision != nil {
		ws := r.Header.Get("X-Ukar-Workspace")
		if ws == "" {
			ws = h.d.BootWorkspaceID
		}
		if ws != "" {
			h.d.OnDecision(r.Context(), ws, item)
		}
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *QAHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req qaListReq
	if !decodeJSON(w, r, &req) {
		return
	}
	items, err := h.d.Svc.List(r.Context(), sessionqa.ListCmd{
		Channel: req.Channel,
		Status:  req.Status,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *QAHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req qaStatusReq
	if !decodeJSON(w, r, &req) {
		return
	}
	item, err := h.d.Svc.Status(r.Context(), sessionqa.StatusCmd{
		Channel: req.Channel,
		EntryID: req.EntryID,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}
