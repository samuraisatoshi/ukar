package kbhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ---------------------------------------------------------------------------
// Service port
// ---------------------------------------------------------------------------

// TipSvc is the application-level port for tip operations used by the HTTP
// layer. The concrete *tipapp.TipService satisfies it structurally.
type TipSvc interface {
	Add(ctx context.Context, t tip.Tip) (tip.Tip, error)
	Update(ctx context.Context, workspaceID, tipID, content string, category tip.Category) (tip.Tip, error)
	List(ctx context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error)
	Delete(ctx context.Context, tipID string) error
	Search(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error)
	SessionLoad(ctx context.Context, workspaceID string, k int) (string, error)
	BulkLoad(ctx context.Context, workspaceID string, tips []tip.Tip) (added, skipped int, err error)
}

// ---------------------------------------------------------------------------
// Handler wiring
// ---------------------------------------------------------------------------

// TipDeps bundles all dependencies TipHandlers needs.
type TipDeps struct{ Svc TipSvc }

// TipHandlers dispatches POST /tools/workspace.tip-* requests. Each handler
// decodes JSON, invokes the service, encodes the result, and maps errors to
// status codes without leaking internals.
type TipHandlers struct{ deps TipDeps }

// NewTipHandlers constructs TipHandlers from its dependencies.
func NewTipHandlers(deps TipDeps) *TipHandlers { return &TipHandlers{deps: deps} }

// Register attaches every tip tool endpoint to mux.
func (h *TipHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.tip-add", h.handleTipAdd)
	mux.HandleFunc("POST /tools/workspace.tip-update", h.handleTipUpdate)
	mux.HandleFunc("POST /tools/workspace.tip-list", h.handleTipList)
	mux.HandleFunc("POST /tools/workspace.tip-delete", h.handleTipDelete)
	mux.HandleFunc("POST /tools/workspace.tip-search", h.handleTipSearch)
	mux.HandleFunc("POST /tools/workspace.tip-session-load", h.handleTipSessionLoad)
	mux.HandleFunc("POST /tools/workspace.tip-bulk-load", h.handleTipBulkLoad)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// tipErr maps tip domain sentinels to HTTP status codes.
func tipErr(err error) int {
	switch {
	case errors.Is(err, tip.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, tip.ErrDuplicateContent):
		return http.StatusConflict
	case errors.Is(err, tip.ErrContentTooLong),
		errors.Is(err, tip.ErrUnknownCategory):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type tipAddReq struct {
	WorkspaceID string `json:"workspace_id"`
	Content     string `json:"content"`
	Category    string `json:"category"`
}

type tipAddResp struct {
	ID          string `json:"id"`
	ContentHash string `json:"content_hash"`
	CreatedAt   string `json:"created_at"`
}

type tipUpdateReq struct {
	WorkspaceID string `json:"workspace_id"`
	TipID       string `json:"tip_id"`
	Content     string `json:"content"`
	Category    string `json:"category"`
}

type tipListReq struct {
	WorkspaceID string `json:"workspace_id"`
	Category    string `json:"category"`
}

type tipSlim struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Content  string `json:"content"`
}

type tipDeleteReq struct {
	TipID string `json:"tip_id"`
}

type tipSearchReq struct {
	WorkspaceID string `json:"workspace_id"`
	Query       string `json:"query"`
	K           int    `json:"k"`
}

type tipSessionLoadReq struct {
	WorkspaceID string `json:"workspace_id"`
	K           int    `json:"k"`
}

type tipSessionLoadResp struct {
	ContextBlock string `json:"context_block"`
	Count        int    `json:"count"`
}

type tipBulkItem struct {
	Content  string `json:"content"`
	Category string `json:"category"`
}

type tipBulkLoadReq struct {
	WorkspaceID string        `json:"workspace_id"`
	Tips        []tipBulkItem `json:"tips"`
}

type tipBulkLoadResp struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *TipHandlers) handleTipAdd(w http.ResponseWriter, r *http.Request) {
	var req tipAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.Content == "" {
		httputil.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}
	cat := tip.Category(req.Category)
	if cat == "" {
		cat = tip.CategoryFunctional
	}
	t, newErr := tip.NewTip(req.WorkspaceID, req.Content, cat)
	if newErr != nil {
		httputil.WriteError(w, tipErr(newErr), newErr.Error())
		return
	}
	stored, err := h.deps.Svc.Add(r.Context(), t)
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tipAddResp{
		ID:          stored.ID,
		ContentHash: stored.ContentHash(),
		CreatedAt:   stored.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	})
}

// handleTipUpdate edits a tip's content/category in place (preserving id/created_at)
// and re-indexes it (CD-KB-TIP-CRUD), replacing the delete-and-re-add workaround.
// Category defaults to functional when omitted, matching tip-add.
func (h *TipHandlers) handleTipUpdate(w http.ResponseWriter, r *http.Request) {
	var req tipUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.TipID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "tip_id is required")
		return
	}
	if req.Content == "" {
		httputil.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}
	cat := tip.Category(req.Category)
	if cat == "" {
		cat = tip.CategoryFunctional
	}
	updated, err := h.deps.Svc.Update(r.Context(), req.WorkspaceID, req.TipID, req.Content, cat)
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tipSlim{ID: updated.ID, Category: string(updated.Category), Content: updated.Content})
}

func (h *TipHandlers) handleTipList(w http.ResponseWriter, r *http.Request) {
	var req tipListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	tips, err := h.deps.Svc.List(r.Context(), req.WorkspaceID, tip.Category(req.Category))
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	slim := make([]tipSlim, 0, len(tips))
	for _, t := range tips {
		slim = append(slim, tipSlim{ID: t.ID, Category: string(t.Category), Content: t.Content})
	}
	httputil.WriteJSON(w, http.StatusOK, slim)
}

func (h *TipHandlers) handleTipDelete(w http.ResponseWriter, r *http.Request) {
	var req tipDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.TipID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "tip_id is required")
		return
	}
	if err := h.deps.Svc.Delete(r.Context(), req.TipID); err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *TipHandlers) handleTipSearch(w http.ResponseWriter, r *http.Request) {
	var req tipSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	k := req.K
	if k <= 0 {
		k = 5
	}
	tips, err := h.deps.Svc.Search(r.Context(), req.WorkspaceID, req.Query, k)
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tips)
}

func (h *TipHandlers) handleTipSessionLoad(w http.ResponseWriter, r *http.Request) {
	var req tipSessionLoadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	k := req.K
	if k <= 0 {
		k = 10
	}
	block, err := h.deps.Svc.SessionLoad(r.Context(), req.WorkspaceID, k)
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	count := countBulletLines(block)
	httputil.WriteJSON(w, http.StatusOK, tipSessionLoadResp{ContextBlock: block, Count: count})
}

// countBulletLines counts lines starting with "- " as a proxy for tip count.
func countBulletLines(s string) int {
	count := 0
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			line := s[start:i]
			if len(line) > 2 && line[0] == '-' && line[1] == ' ' {
				count++
			}
			start = i + 1
		}
	}
	return count
}

func (h *TipHandlers) handleTipBulkLoad(w http.ResponseWriter, r *http.Request) {
	var req tipBulkLoadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	tips := make([]tip.Tip, 0, len(req.Tips))
	for _, item := range req.Tips {
		cat := tip.Category(item.Category)
		if cat == "" {
			cat = tip.CategoryFunctional
		}
		t, newErr := tip.NewTip(req.WorkspaceID, item.Content, cat)
		if newErr != nil {
			httputil.WriteError(w, tipErr(newErr), newErr.Error())
			return
		}
		tips = append(tips, t)
	}
	added, skipped, err := h.deps.Svc.BulkLoad(r.Context(), req.WorkspaceID, tips)
	if err != nil {
		httputil.WriteError(w, tipErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tipBulkLoadResp{Added: added, Skipped: skipped})
}
