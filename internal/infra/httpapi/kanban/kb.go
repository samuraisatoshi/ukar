package kbhttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ---------------------------------------------------------------------------
// Service port — local interface lets tests inject fakes without depending on
// the concrete kbapp service. The concrete *kbapp.KBService satisfies it
// structurally.
// ---------------------------------------------------------------------------

// KBSvc is the KB use-case surface used by the HTTP layer.
type KBSvc interface {
	Add(ctx context.Context, e kb.KBEntry) (kb.KBEntry, error)
	Publish(ctx context.Context, id string) (kb.KBEntry, error)
	Deprecate(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (kb.KBEntry, error)
	List(ctx context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error)
	Update(ctx context.Context, id string, problem string, failedApproaches []kb.Approach, solution, solutionContext, rationale string, tags []string) error
	Delete(ctx context.Context, id string) error
	Search(ctx context.Context, workspaceID, query string, k int, tags []string) ([]kb.KBEntry, error)
	SessionLoad(ctx context.Context, workspaceID string, k int) (string, error)
}

// KBDeps bundles the dependencies KBHandlers needs.
type KBDeps struct {
	Svc         KBSvc
	GraphSearch *kbapp.KBSearchService // optional; enables BFS traversal on workspace.kb-search
	Activator   kbapp.KBActivator      // optional; enables Hebbian weight updates on workspace.kb-activate
}

// KBHandlers dispatches POST /tools/workspace.kb-* requests. Each handler
// decodes JSON, invokes the service, encodes the result, and maps errors to
// status codes without leaking internals.
type KBHandlers struct {
	deps KBDeps
}

// NewKBHandlers constructs KBHandlers from its dependencies.
func NewKBHandlers(deps KBDeps) *KBHandlers {
	return &KBHandlers{deps: deps}
}

// Register attaches every KB tool endpoint to mux.
func (h *KBHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.kb-add", h.handleKBAdd)
	mux.HandleFunc("POST /tools/workspace.kb-publish", h.handleKBPublish)
	mux.HandleFunc("POST /tools/workspace.kb-deprecate", h.handleKBDeprecate)
	mux.HandleFunc("POST /tools/workspace.kb-get", h.handleKBGet)
	mux.HandleFunc("POST /tools/workspace.kb-list", h.handleKBList)
	mux.HandleFunc("POST /tools/workspace.kb-update", h.handleKBUpdate)
	mux.HandleFunc("POST /tools/workspace.kb-delete", h.handleKBDelete)
	mux.HandleFunc("POST /tools/workspace.kb-search", h.handleKBSearch)
	mux.HandleFunc("POST /tools/workspace.kb-session-load", h.handleKBSessionLoad)
	mux.HandleFunc("POST /tools/workspace.kb-activate", h.handleKBActivate)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// kbErr maps KB domain sentinels to HTTP status codes. Transition/update
// violations are 422; not-found is 404; unknown errors are 500.
func kbErr(err error) int {
	switch {
	case errors.Is(err, kb.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, kb.ErrInvalidTransition),
		errors.Is(err, kb.ErrCannotUpdatePublished),
		errors.Is(err, kb.ErrCannotUpdateDeprecated),
		errors.Is(err, kb.ErrProblemTooLong),
		errors.Is(err, kb.ErrSolutionTooLong):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type kbAddReq struct {
	WorkspaceID       string              `json:"workspace_id"`
	Problem           string              `json:"problem"`
	FailedApproaches  []kb.Approach       `json:"failed_approaches"`
	FailedAttempts    []kb.FailedAttempt  `json:"failed_attempts"`
	Solution          string              `json:"solution"`
	SolutionContext   string              `json:"solution_context"`
	Rationale         string              `json:"rationale"`
	Tags              []string            `json:"tags"`
	Context           string              `json:"context"`
	CounterConditions string              `json:"counter_conditions"`
	Confidence        float32             `json:"confidence"`
	CardID            string              `json:"card_id"`
	SprintID          string              `json:"sprint_id"`
	SessionID         string              `json:"session_id"`
}

type kbIDReq struct {
	KBID string `json:"kb_id"`
}

// kbUpdateReq uses pointer fields so an omitted key (nil) preserves the current value
// while a present key (even empty) overwrites it. This makes editing a published entry
// non-destructive: a partial update never blanks live knowledge (CD-KB-TIP-CRUD).
type kbUpdateReq struct {
	KBID             string         `json:"kb_id"`
	Problem          *string        `json:"problem"`
	FailedApproaches *[]kb.Approach `json:"failed_approaches"`
	Solution         *string        `json:"solution"`
	SolutionContext  *string        `json:"solution_context"`
	Rationale        *string        `json:"rationale"`
	Tags             *[]string      `json:"tags"`
}

type kbListReq struct {
	WorkspaceID string   `json:"workspace_id"`
	Status      string   `json:"status"`
	Tags        []string `json:"tags"`
}

type kbSearchReq struct {
	WorkspaceID string   `json:"workspace_id"`
	Query       string   `json:"query"`
	K           int      `json:"k"`
	Depth       int      `json:"depth,omitempty"` // BFS depth; default 2 when GraphSearch is wired
	Tags        []string `json:"tags,omitempty"`  // optional: scope results to entries carrying every tag listed
}

type kbSearchResult struct {
	ID              string  `json:"id"`
	ProblemExcerpt  string  `json:"problem_excerpt"`
	SolutionExcerpt string  `json:"solution_excerpt"`
	Confidence      float32 `json:"confidence,omitempty"`
	RetrievalCount  int     `json:"retrieval_count,omitempty"`
}

type kbSessionLoadReq struct {
	WorkspaceID string `json:"workspace_id"`
	K           int    `json:"k"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *KBHandlers) handleKBAdd(w http.ResponseWriter, r *http.Request) {
	var req kbAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Problem == "" || req.Solution == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id, problem, and solution are required")
		return
	}
	entry, err := kb.NewKBEntry(
		req.WorkspaceID, req.Problem,
		req.FailedApproaches,
		req.Solution, req.SolutionContext, req.Rationale,
		req.Tags,
	)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	entry.FailedAttempts = req.FailedAttempts
	entry.Context = req.Context
	entry.CounterConditions = req.CounterConditions
	if req.Confidence > 0 {
		entry.Confidence = req.Confidence
	} else {
		entry.Confidence = 0.7
	}
	entry.CardID = req.CardID
	entry.SprintID = req.SprintID
	entry.SessionID = req.SessionID
	stored, err := h.deps.Svc.Add(r.Context(), entry)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"id": stored.ID, "status": string(stored.Status)})
}

func (h *KBHandlers) handleKBPublish(w http.ResponseWriter, r *http.Request) {
	var req kbIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id is required")
		return
	}
	entry, err := h.deps.Svc.Publish(r.Context(), req.KBID)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"id":               entry.ID,
		"status":           string(entry.Status),
		"rag_docs_indexed": 2,
	})
}

func (h *KBHandlers) handleKBDeprecate(w http.ResponseWriter, r *http.Request) {
	var req kbIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id is required")
		return
	}
	if err := h.deps.Svc.Deprecate(r.Context(), req.KBID); err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *KBHandlers) handleKBGet(w http.ResponseWriter, r *http.Request) {
	var req kbIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id is required")
		return
	}
	entry, err := h.deps.Svc.Get(r.Context(), req.KBID)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, entry)
}

// kbListItem is the slim stub returned by workspace.kb-list.
// Use workspace.kb-get for the full entry.
type kbListItem struct {
	ID             string `json:"id"`
	ProblemExcerpt string `json:"problem_excerpt"`
	Status         string `json:"status"`
}

func (h *KBHandlers) handleKBList(w http.ResponseWriter, r *http.Request) {
	var req kbListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	entries, err := h.deps.Svc.List(r.Context(), req.WorkspaceID, kb.KBStatus(req.Status), req.Tags)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	items := make([]kbListItem, len(entries))
	for i, e := range entries {
		items[i] = kbListItem{ID: e.ID, ProblemExcerpt: kbExcerpt(e.Problem, 120), Status: string(e.Status)}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

func (h *KBHandlers) handleKBUpdate(w http.ResponseWriter, r *http.Request) {
	var req kbUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id is required")
		return
	}
	// Merge onto the current entry so omitted fields are preserved.
	cur, err := h.deps.Svc.Get(r.Context(), req.KBID)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	failed := cur.FailedApproaches
	if req.FailedApproaches != nil {
		failed = *req.FailedApproaches
	}
	tags := cur.Tags
	if req.Tags != nil {
		tags = *req.Tags
	}
	if err := h.deps.Svc.Update(
		r.Context(), req.KBID,
		ptrOr(req.Problem, cur.Problem), failed,
		ptrOr(req.Solution, cur.Solution), ptrOr(req.SolutionContext, cur.SolutionContext), ptrOr(req.Rationale, cur.Rationale),
		tags,
	); err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ptrOr returns *p when p is non-nil (a field was supplied, even if empty), else def
// (the field was omitted — keep the current value).
func ptrOr(p *string, def string) string {
	if p != nil {
		return *p
	}
	return def
}

func (h *KBHandlers) handleKBDelete(w http.ResponseWriter, r *http.Request) {
	var req kbIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id is required")
		return
	}
	if err := h.deps.Svc.Delete(r.Context(), req.KBID); err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *KBHandlers) handleKBSearch(w http.ResponseWriter, r *http.Request) {
	var req kbSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and query are required")
		return
	}

	// BFS graph search when wired (CD-927); falls back to flat vector search.
	if h.deps.GraphSearch != nil {
		depth := req.Depth
		if depth <= 0 {
			depth = 2
		}
		limit := req.K
		if limit <= 0 {
			limit = 5
		}
		result, err := h.deps.GraphSearch.Search(r.Context(), req.WorkspaceID, req.Query, depth, limit, req.Tags)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, result)
		return
	}

	k := req.K
	if k <= 0 {
		k = 10
	}
	entries, err := h.deps.Svc.Search(r.Context(), req.WorkspaceID, req.Query, k, req.Tags)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	results := make([]kbSearchResult, 0, len(entries))
	for _, e := range entries {
		results = append(results, kbSearchResult{
			ID:              e.ID,
			ProblemExcerpt:  kbExcerpt(e.Problem, 120),
			SolutionExcerpt: kbExcerpt(e.Solution, 200),
			Confidence:      e.Confidence,
			RetrievalCount:  e.RetrievalCount,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, results)
}

func (h *KBHandlers) handleKBSessionLoad(w http.ResponseWriter, r *http.Request) {
	var req kbSessionLoadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	k := req.K
	if k <= 0 {
		k = 20
	}
	block, err := h.deps.Svc.SessionLoad(r.Context(), req.WorkspaceID, k)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}
	entries, listErr := h.deps.Svc.List(r.Context(), req.WorkspaceID, kb.KBPublished, nil)
	if listErr != nil {
		slog.Error("kb session-load: list published entries failed", "workspace_id", req.WorkspaceID, "err", listErr)
		httputil.WriteError(w, kbErr(listErr), listErr.Error())
		return
	}
	count := min(len(entries), k)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"context_block": block,
		"count":         count,
	})
}

type kbActivateReq struct {
	SessionID  string   `json:"session_id"`
	CardID     string   `json:"card_id"`
	KBEntryIDs []string `json:"kb_entry_ids"`
	Outcome    string   `json:"outcome"` // success|overridden|inconclusive
}

func (h *KBHandlers) handleKBActivate(w http.ResponseWriter, r *http.Request) {
	var req kbActivateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.KBEntryIDs) == 0 || req.Outcome == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_entry_ids and outcome are required")
		return
	}
	if h.deps.Activator == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "kb_activate not configured")
		return
	}
	result, err := h.deps.Activator.Activate(r.Context(), kbapp.ActivateRequest{
		SessionID:  req.SessionID,
		CardID:     req.CardID,
		KBEntryIDs: req.KBEntryIDs,
		Outcome:    req.Outcome,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// kbExcerpt returns at most max runes from s, appending "..." when truncated.
func kbExcerpt(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}
