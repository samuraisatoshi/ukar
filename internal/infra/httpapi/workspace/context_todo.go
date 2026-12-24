package wshttp

import (
	"net/http"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// ContextTodoHandlers dispatches context.todo-* endpoints.
type ContextTodoHandlers struct{ svc *appctx.NoteService }

// NewContextTodoHandlers constructs the handler.
func NewContextTodoHandlers(svc *appctx.NoteService) *ContextTodoHandlers {
	return &ContextTodoHandlers{svc: svc}
}

// Register attaches the three todo endpoints to mux.
func (h *ContextTodoHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/context.todo-add", h.handleAdd)
	mux.HandleFunc("POST /tools/context.todo-complete", h.handleComplete)
	mux.HandleFunc("POST /tools/context.todo-list", h.handleList)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type todoAddReq struct {
	WorkspaceID string   `json:"workspace_id"`
	SessionID   string   `json:"session_id"`
	Content     string   `json:"content"`
	Priority    int      `json:"priority"`
	Tags        []string `json:"tags"`
}

type todoCompleteReq struct {
	ID string `json:"id"`
}

type todoListReq struct {
	WorkspaceID string `json:"workspace_id"`
	Status      string `json:"status"` // "open" | "done" | "" (all)
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ContextTodoHandlers) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req todoAddReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Content == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and content are required")
		return
	}
	if req.Priority == 0 {
		req.Priority = 3
	}
	todo, err := h.svc.AddTodo(r.Context(), req.WorkspaceID, req.SessionID, req.Content, req.Priority, req.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, todo)
}

func (h *ContextTodoHandlers) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req todoCompleteReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.CompleteTodo(r.Context(), req.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": "done"})
}

func (h *ContextTodoHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req todoListReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	var statusFilter *ctxdomain.TodoStatus
	if req.Status != "" {
		s := ctxdomain.TodoStatus(req.Status)
		statusFilter = &s
	}
	todos, err := h.svc.ListTodos(r.Context(), req.WorkspaceID, statusFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if todos == nil {
		todos = []ctxdomain.Todo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"todos": todos})
}
