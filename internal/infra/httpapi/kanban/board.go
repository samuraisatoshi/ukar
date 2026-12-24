package kbhttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerBoard attaches board-view endpoints to mux.
func (h *KanbanHandlers) registerBoard(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.board-view", h.handleBoardView)
	mux.HandleFunc("POST /tools/kanban.board-wip", h.handleBoardWIP)
	mux.HandleFunc("POST /tools/kanban.board-stats", h.handleBoardStats)
}

// ---------------------------------------------------------------------------
// Board handlers
// ---------------------------------------------------------------------------

type boardViewReq struct {
	IncludeDone bool   `json:"include_done"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *KanbanHandlers) handleBoardView(w http.ResponseWriter, r *http.Request) {
	var req boardViewReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = h.effectiveWS(r)
	}
	v, err := h.boardSvc(r).View(r.Context(), req.IncludeDone, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, v)
}

func (h *KanbanHandlers) handleBoardWIP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	wip, err := h.boardSvc(r).WIP(r.Context(), req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, wip)
}

func (h *KanbanHandlers) handleBoardStats(w http.ResponseWriter, r *http.Request) {
	st, err := h.boardSvc(r).Statistics(r.Context())
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, st)
}

// ---------------------------------------------------------------------------
// Shared card projection types
// ---------------------------------------------------------------------------

// cardSlim is the default response for card-create and card-get.
type cardSlim struct {
	ID          string             `json:"id"`
	WorkspaceID string             `json:"workspace_id"`
	Title       string             `json:"title"`
	Status      string             `json:"status"`
	Priority    string             `json:"priority,omitempty"`
	EpicID      string             `json:"epic_id,omitempty"`
	SprintID    string             `json:"sprint_id,omitempty"`
	Agent       string             `json:"agent,omitempty"`
	Description string             `json:"description,omitempty"`
	Criteria    []kanban.Criterion `json:"criteria,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
}

// cardFull is kanban.card-get's full=true response (CD-WEB-023/CD-WEB-024):
// the raw domain kanban.Card struct carries NO json tags, so marshaling it
// directly (as the handler did before this fix) serialized PascalCase keys
// ("ScopeDoc", "GitState": {"CommittedAt": ...}) that silently mismatched
// every caller written against the snake_case shape cardSlim already uses —
// confirmed: the SPA's card-detail panel had been unable to render DependsOn/
// GitState/ScopeDoc for any card, not because those fields were actually
// empty in the domain, but because the client never got them in a shape it
// could parse. Scoped to exactly the fields ukar-web's Card type reads today —
// not a 1:1 dump of kanban.Card (GateTasks/PipelineID/StatusHistory/etc. have
// no consumer yet).
type cardFull struct {
	ID              string             `json:"id"`
	Title           string             `json:"title"`
	Description     string             `json:"description,omitempty"`
	Status          string             `json:"status"`
	Priority        string             `json:"priority,omitempty"`
	EpicID          string             `json:"epic_id,omitempty"`
	SprintID        string             `json:"sprint_id,omitempty"`
	Agent           string             `json:"agent,omitempty"`
	ScopeDoc        string             `json:"scope_doc,omitempty"`
	Branch          string             `json:"branch,omitempty"`
	Criteria        []kanban.Criterion `json:"criteria,omitempty"`
	DependsOn       []string           `json:"depends_on,omitempty"`
	Blocks          []string           `json:"blocks,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
	StartedAt       time.Time          `json:"started_at,omitempty"`
	ActualTokens    int                `json:"actual_tokens,omitempty"`
	EstimatedTokens int                `json:"estimated_tokens,omitempty"`
	GitState        cardFullGitState   `json:"git_state"`
	Metadata        map[string]string  `json:"metadata,omitempty"`
}

type cardFullGitState struct {
	CommittedAt *time.Time `json:"committed_at,omitempty"`
	PushedAt    *time.Time `json:"pushed_at,omitempty"`
	MergedAt    *time.Time `json:"merged_at,omitempty"`
}

func toFullCard(c kanban.Card) cardFull {
	return cardFull{
		ID:              c.ID,
		Title:           c.Title,
		Description:     c.Description,
		Status:          string(c.Status),
		Priority:        string(c.Priority),
		EpicID:          c.EpicID,
		SprintID:        c.SprintID,
		Agent:           c.Agent,
		ScopeDoc:        c.ScopeDoc,
		Branch:          c.Branch,
		Criteria:        c.Criteria,
		DependsOn:       c.DependsOn,
		Blocks:          c.Blocks,
		CreatedAt:       c.CreatedAt,
		StartedAt:       c.StartedAt,
		ActualTokens:    c.ActualTokens,
		EstimatedTokens: c.EstimatedTokens,
		GitState: cardFullGitState{
			CommittedAt: c.GitState.CommittedAt,
			PushedAt:    c.GitState.PushedAt,
			MergedAt:    c.GitState.MergedAt,
		},
		Metadata: c.Metadata,
	}
}

func toSlimCard(c kanban.Card) cardSlim {
	return cardSlim{
		ID:          c.ID,
		WorkspaceID: c.WorkspaceID,
		Title:       c.Title,
		Status:      string(c.Status),
		Priority:    string(c.Priority),
		EpicID:      c.EpicID,
		SprintID:    c.SprintID,
		Agent:       c.Agent,
		Description: c.Description,
		Criteria:    c.Criteria,
		CreatedAt:   c.CreatedAt,
	}
}

// cardSummary is the slim projection returned by kanban.card-list.
type cardSummary struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
	SprintID string `json:"sprint_id,omitempty"`
	EpicID   string `json:"epic_id,omitempty"`
	Agent    string `json:"agent,omitempty"`
}

