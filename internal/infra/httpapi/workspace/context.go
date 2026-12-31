package wshttp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// sessionContextLoader is a narrow port for loading a formatted context block
// from the tip or KB bounded contexts. tipapp.TipService and kbapp.KBService
// both satisfy it structurally via their SessionLoad method.
type sessionContextLoader interface {
	SessionLoad(ctx context.Context, workspaceID string, k int) (string, error)
}

// kbPriorsLoader provides KB priors for session enrichment (CD-930).
type kbPriorsLoader interface {
	SearchPriors(ctx context.Context, workspaceID, query string, threshold float64, limit int) ([]kbapp.KBPrior, error)
}

// ContextHandlers dispatches context/session/note/checkpoint endpoints.
type ContextHandlers struct {
	session        *appctx.SessionService
	note           *appctx.NoteService
	failedAttempts *appctx.FailedAttemptService // optional; nil = 503 on anti-loop endpoints
	tipLoader      sessionContextLoader         // optional; nil = no tip context injected
	kbLoader       sessionContextLoader         // optional; nil = no kb context injected
	kbPriors       kbPriorsLoader                                        // optional; nil = no KB priors on session start
	episodicBrief  func(ctx context.Context, ws, cardID, query string) any // optional; nil = no episodic briefing
}

// WithEpisodicBrief attaches an optional fail-open episodic briefing loader for session start.
func WithEpisodicBrief(fn func(ctx context.Context, ws, cardID, query string) any) func(*ContextHandlers) {
	return func(h *ContextHandlers) { h.episodicBrief = fn }
}

// NewContextHandlers constructs ContextHandlers. Pass WithTipLoader and
// WithKBLoader to inject workspace tip/KB context blocks at session start.
func NewContextHandlers(session *appctx.SessionService, note *appctx.NoteService, opts ...func(*ContextHandlers)) *ContextHandlers {
	h := &ContextHandlers{session: session, note: note}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// WithTipLoader enables automatic tip context injection at session start.
func WithTipLoader(l sessionContextLoader) func(*ContextHandlers) {
	return func(h *ContextHandlers) { h.tipLoader = l }
}

// WithKBLoader enables automatic KB context injection at session start.
func WithKBLoader(l sessionContextLoader) func(*ContextHandlers) {
	return func(h *ContextHandlers) { h.kbLoader = l }
}

// WithKBPriorsLoader enables KB priors injection on session start when card context provided.
func WithKBPriorsLoader(l kbPriorsLoader) func(*ContextHandlers) {
	return func(h *ContextHandlers) { h.kbPriors = l }
}

// WithFailedAttemptService enables failed-attempt recording and compact resume endpoints.
func WithFailedAttemptService(s *appctx.FailedAttemptService) func(*ContextHandlers) {
	return func(h *ContextHandlers) { h.failedAttempts = s }
}

// Register attaches every context endpoint to mux.
func (h *ContextHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/context.session-start", h.handleSessionStart)
	mux.HandleFunc("POST /tools/context.session-finish", h.handleSessionFinish)
	mux.HandleFunc("GET /tools/context.session-list", h.handleSessionList)
	mux.HandleFunc("POST /tools/context.checkpoint", h.handleCheckpoint)
	mux.HandleFunc("POST /tools/context.checkpoint-list", h.handleCheckpointList)
	mux.HandleFunc("POST /tools/context.note-add", shape.Mutation(h.handleNoteAdd, noteReceipt))
	mux.HandleFunc("POST /tools/context.decision-trail-report", h.handleDecisionTrailReport)
	mux.HandleFunc("POST /tools/context.failed-attempt-record", h.handleFailedAttemptRecord)
	mux.HandleFunc("POST /tools/context.compact-resume", h.handleCompactResume)
	mux.HandleFunc("GET /tools/context.search", h.handleSearch)
}

// ---------------------------------------------------------------------------
// Session endpoints
// ---------------------------------------------------------------------------

type sessionStartReq struct {
	WorkspaceID     string `json:"workspaceId"`
	Purpose         string `json:"purpose"`
	AgentName       string `json:"agentName"`
	SessionType     string `json:"sessionType"`
	WhereBinding    string `json:"whereBinding"`
	CardID          string `json:"cardId"`          // optional; triggers KB priors lookup
	CardTitle       string `json:"cardTitle"`       // optional; used for KB query
	CardDescription string `json:"cardDescription"` // optional; used for KB query
}

func (h *ContextHandlers) handleSessionStart(w http.ResponseWriter, r *http.Request) {
	var req sessionStartReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Purpose == "" {
		writeError(w, http.StatusBadRequest, "workspaceId and purpose are required")
		return
	}
	st := ctxdomain.SessionType(req.SessionType)
	if st == "" {
		st = ctxdomain.SessionTypeCardWork
	}
	sess, err := h.session.StartSession(r.Context(), req.WorkspaceID, req.Purpose, req.AgentName, st, req.WhereBinding)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	if h.tipLoader == nil && h.kbLoader == nil && h.kbPriors == nil && h.episodicBrief == nil {
		writeJSON(w, http.StatusOK, sess)
		return
	}
	type sessionResp struct {
		*ctxdomain.Session
		TipContext     string          `json:"tip_context,omitempty"`
		KBContext      string          `json:"kb_context,omitempty"`
		KBPriors       []kbapp.KBPrior `json:"kb_priors,omitempty"`
		EpisodicMemory any             `json:"episodic_memory,omitempty"`
	}
	resp := sessionResp{Session: &sess}
	if h.tipLoader != nil {
		if block, tipErr := h.tipLoader.SessionLoad(r.Context(), req.WorkspaceID, 10); tipErr == nil {
			resp.TipContext = block
		}
	}
	if h.kbLoader != nil {
		if block, kbErr := h.kbLoader.SessionLoad(r.Context(), req.WorkspaceID, 5); kbErr == nil {
			resp.KBContext = block
		}
	}
	if h.kbPriors != nil && req.CardID != "" {
		query := buildKBQuery(req.CardTitle, req.CardDescription)
		if query == "" {
			query = req.CardID
		}
		priorsC := make(chan []kbapp.KBPrior, 1)
		go func() {
			tctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if p, err := h.kbPriors.SearchPriors(tctx, req.WorkspaceID, query, 0.65, 3); err == nil {
				priorsC <- p
			} else {
				priorsC <- nil
			}
		}()
		select {
		case p := <-priorsC:
			resp.KBPriors = p
		case <-time.After(200 * time.Millisecond):
			// timeout — omit kb_priors silently
		}
	}
	if h.episodicBrief != nil {
		q := buildKBQuery(req.CardTitle, req.CardDescription)
		if q == "" {
			q = req.Purpose
		}
		resp.EpisodicMemory = h.episodicBrief(r.Context(), req.WorkspaceID, req.CardID, q)
	}
	writeJSON(w, http.StatusOK, resp)
}

type sessionFinishReq struct {
	SessionID string `json:"sessionId"`
	Summary   string `json:"summary"`
}

func (h *ContextHandlers) handleSessionFinish(w http.ResponseWriter, r *http.Request) {
	var req sessionFinishReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}
	sess, err := h.session.FinishSession(r.Context(), req.SessionID, req.Summary)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	// CD-963: if session had blocker notes, suggest KB capture.
	if h.note != nil {
		blocker := ctxdomain.NoteTypeBlocker
		notes, _ := h.note.SearchContext(r.Context(), sess.WorkspaceID, "", ctxdomain.SearchOpts{NoteType: &blocker})
		count := 0
		for _, n := range notes {
			if n.SessionID == req.SessionID {
				count++
			}
		}
		if count > 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"session":     sess,
				"kb_reminder": "Sessão com bloqueios registrados — capture lições aprendidas via workspace_kb-add.",
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, sess)
}

func (h *ContextHandlers) handleSessionList(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspaceId")
	if wsID == "" {
		writeError(w, http.StatusBadRequest, "workspaceId query param is required")
		return
	}
	sessions, err := h.session.ListSessions(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sessions)
}

// ---------------------------------------------------------------------------
// Checkpoint endpoint
// ---------------------------------------------------------------------------

type checkpointReq struct {
	SessionID     string `json:"sessionId"`
	Content       string `json:"content"`
	CurrentAction string `json:"currentAction"`
	PlanState     string `json:"planState"`
}

func (h *ContextHandlers) handleCheckpoint(w http.ResponseWriter, r *http.Request) {
	var req checkpointReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" || req.Content == "" {
		writeError(w, http.StatusBadRequest, "sessionId and content are required")
		return
	}
	cp, err := h.session.SaveCheckpoint(r.Context(), req.SessionID, req.Content, req.CurrentAction, req.PlanState)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

// ---------------------------------------------------------------------------
// Checkpoint list endpoint
// ---------------------------------------------------------------------------

type checkpointListReq struct {
	SessionID string `json:"session_id"`
}

func (h *ContextHandlers) handleCheckpointList(w http.ResponseWriter, r *http.Request) {
	var req checkpointListReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	checkpoints, err := h.session.ListCheckpoints(r.Context(), req.SessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints, "count": len(checkpoints)})
}

// ---------------------------------------------------------------------------
// Note endpoint
// ---------------------------------------------------------------------------

type noteAddReq struct {
	WorkspaceID string   `json:"workspaceId"`
	SessionID   string   `json:"sessionId"`
	Content     string   `json:"content"`
	Type        string   `json:"type"`
	Tags        []string `json:"tags"`
}

func (h *ContextHandlers) handleNoteAdd(w http.ResponseWriter, r *http.Request) {
	var req noteAddReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Content == "" {
		writeError(w, http.StatusBadRequest, "workspaceId and content are required")
		return
	}
	nt := ctxdomain.NoteType(req.Type)
	if nt == "" {
		nt = ctxdomain.NoteTypeNote
	}
	n, err := h.note.AddNote(r.Context(), req.WorkspaceID, req.SessionID, req.Content, nt, req.Tags)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// ---------------------------------------------------------------------------
// Search endpoint
// ---------------------------------------------------------------------------

func (h *ContextHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspaceId")
	q := r.URL.Query().Get("q")
	if wsID == "" || q == "" {
		writeError(w, http.StatusBadRequest, "workspaceId and q query params are required")
		return
	}
	var opts ctxdomain.SearchOpts
	if nt := r.URL.Query().Get("noteType"); nt != "" {
		v := ctxdomain.NoteType(nt)
		opts.NoteType = &v
	}
	results, err := h.note.SearchContext(r.Context(), wsID, q, opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, results)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

func (h *ContextHandlers) handleDecisionTrailReport(w http.ResponseWriter, r *http.Request) {
	if h.session == nil || h.note == nil {
		writeError(w, http.StatusServiceUnavailable, "context services unavailable")
		return
	}
	var req struct {
		WorkspaceID      string `json:"workspaceId"`
		WorkspaceIDSnake string `json:"workspace_id"`
		SessionID        string `json:"sessionId"`
		SessionIDSnake   string `json:"session_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ws := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	if ws == "" {
		ws = strings.TrimSpace(req.WorkspaceID)
	}
	if ws == "" {
		ws = strings.TrimSpace(req.WorkspaceIDSnake)
	}
	if ws == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	sid := strings.TrimSpace(req.SessionID)
	if sid == "" {
		sid = strings.TrimSpace(req.SessionIDSnake)
	}
	sessions, checkpoints := h.session.Repositories()
	notes := h.note.NoteRepository()
	trail, err := appctx.DecisionTrail(r.Context(), sessions, checkpoints, notes, ws, sid)
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, trail)
}

func contextErr(err error) int {
	if errors.Is(err, ctxdomain.ErrSessionNotFound) {
		return http.StatusNotFound
	}
	if errors.Is(err, ctxdomain.ErrInvalidTransition) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusInternalServerError
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type failedAttemptRecordReq struct {
	WorkspaceID       string `json:"workspace_id"`
	WorkspaceIDCamel  string `json:"workspaceId"`
	SessionID         string `json:"session_id"`
	SessionIDCamel    string `json:"sessionId"`
	CardID            string `json:"card_id"`
	CardIDCamel       string `json:"cardId"`
	TaskID            string `json:"task_id"`
	TaskIDCamel       string `json:"taskId"`
	Approach          string `json:"approach"`
	ErrorSummary      string `json:"error_summary"`
	ErrorSummaryCamel string `json:"errorSummary"`
	PremiseID         string `json:"premise_id"`
	PremiseIDCamel    string `json:"premiseId"`
}

func (h *ContextHandlers) handleFailedAttemptRecord(w http.ResponseWriter, r *http.Request) {
	if h.failedAttempts == nil {
		writeError(w, http.StatusServiceUnavailable, "failed attempt service unavailable")
		return
	}
	var req failedAttemptRecordReq
	if !decodeJSON(w, r, &req) {
		return
	}
	ws := firstNonEmpty(r.Header.Get("X-Ukar-Workspace"), req.WorkspaceID, req.WorkspaceIDCamel)
	approach := strings.TrimSpace(req.Approach)
	errSummary := firstNonEmpty(req.ErrorSummary, req.ErrorSummaryCamel)
	if ws == "" || approach == "" || errSummary == "" {
		writeError(w, http.StatusBadRequest, "workspace_id, approach, and error_summary are required")
		return
	}
	res, err := h.failedAttempts.RecordFailedAttempt(r.Context(), appctx.RecordFailedAttemptInput{
		WorkspaceID:  ws,
		SessionID:    firstNonEmpty(req.SessionID, req.SessionIDCamel),
		CardID:       firstNonEmpty(req.CardID, req.CardIDCamel),
		TaskID:       firstNonEmpty(req.TaskID, req.TaskIDCamel),
		Approach:     approach,
		ErrorSummary: errSummary,
		PremiseID:    firstNonEmpty(req.PremiseID, req.PremiseIDCamel),
	})
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type compactResumeReq struct {
	WorkspaceID      string `json:"workspace_id"`
	WorkspaceIDCamel string `json:"workspaceId"`
	SessionID        string `json:"session_id"`
	SessionIDCamel   string `json:"sessionId"`
	CardID           string `json:"card_id"`
	CardIDCamel      string `json:"cardId"`
	TaskID           string `json:"task_id"`
	TaskIDCamel      string `json:"taskId"`
	MaxTokens        int    `json:"max_tokens"`
	MaxTokensCamel   int    `json:"maxTokens"`
}

func (h *ContextHandlers) handleCompactResume(w http.ResponseWriter, r *http.Request) {
	if h.failedAttempts == nil {
		writeError(w, http.StatusServiceUnavailable, "failed attempt service unavailable")
		return
	}
	var req compactResumeReq
	if !decodeJSON(w, r, &req) {
		return
	}
	ws := firstNonEmpty(r.Header.Get("X-Ukar-Workspace"), req.WorkspaceID, req.WorkspaceIDCamel)
	if ws == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = req.MaxTokensCamel
	}
	pkt, err := h.failedAttempts.BuildCompactResume(r.Context(), appctx.CompactResumeInput{
		WorkspaceID: ws,
		SessionID:   firstNonEmpty(req.SessionID, req.SessionIDCamel),
		CardID:      firstNonEmpty(req.CardID, req.CardIDCamel),
		TaskID:      firstNonEmpty(req.TaskID, req.TaskIDCamel),
		MaxTokens:   maxTokens,
	})
	if err != nil {
		writeError(w, contextErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkt)
}
