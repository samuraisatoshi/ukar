package wshttp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceHandlers dispatches workspace HTTP endpoints.
type WorkspaceHandlers struct {
	svc  *appworkspace.WorkspaceService
	pool *pgxpool.Pool // used to seed workspace_sequences on register (CD-632)
}

// NewWorkspaceHandlers constructs workspace HTTP handlers.
// pool is required to seed the card-ID sequence when a workspace is registered.
func NewWorkspaceHandlers(svc *appworkspace.WorkspaceService, pool *pgxpool.Pool) *WorkspaceHandlers {
	return &WorkspaceHandlers{svc: svc, pool: pool}
}

// derivePrefix returns a short uppercase prefix (max 3 chars) derived from the
// workspace name.  Consecutive uppercase letters are preferred; falls back to
// the first letter uppercased; defaults to "CD" when the name is empty.
func derivePrefix(name string) string {
	upper := strings.Map(func(r rune) rune {
		if unicode.IsUpper(r) {
			return r
		}
		return -1
	}, name)
	if len(upper) >= 2 {
		runes := []rune(upper)
		if len(runes) > 3 {
			runes = runes[:3]
		}
		return string(runes)
	}
	if name != "" {
		return strings.ToUpper(string([]rune(name)[:1]))
	}
	return "CD"
}

// Register attaches workspace endpoints to mux.
func (h *WorkspaceHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/workspace.list", h.handleList)
	mux.HandleFunc("POST /tools/workspace.info", h.handleInfo)
	mux.HandleFunc("POST /tools/workspace.register", h.handleRegister)
	mux.HandleFunc("POST /tools/workspace.update", h.handleUpdate)
	mux.HandleFunc("POST /tools/workspace.relocate", h.handleRelocate)
	mux.HandleFunc("POST /tools/workspace.link", h.handleLink)
	mux.HandleFunc("POST /tools/workspace.rename", h.handleRename)
	mux.HandleFunc("POST /tools/workspace.get-context", h.handleGetContext)
	mux.HandleFunc("POST /tools/workspace.set-context", h.handleSetContext)
	mux.HandleFunc("POST /tools/workspace.set-env", h.handleSetEnv)
	mux.HandleFunc("POST /tools/workspace.unset-env", h.handleUnsetEnv)
	mux.HandleFunc("POST /tools/workspace.cloud-project-add", h.handleCloudProjectAdd)
	mux.HandleFunc("POST /tools/workspace.cloud-project-remove", h.handleCloudProjectRemove)
	mux.HandleFunc("POST /tools/workspace.external-path-add", h.handleExternalPathAdd)
	mux.HandleFunc("POST /tools/workspace.external-path-remove", h.handleExternalPathRemove)
	mux.HandleFunc("POST /tools/workspace.set-active-env", h.handleSetActiveEnv)
	mux.HandleFunc("GET /tools/workspace.resolve", h.handleResolve)
	mux.HandleFunc("POST /tools/workspace.delete", h.handleDelete)
}

// ── Request / Response types ─────────────────────────────────────────────────

type wsListResp struct {
	Workspaces []wsListItem `json:"workspaces"`
	Total      int          `json:"total"`
}

type wsResolveResp struct {
	Workspaces []wsListItem `json:"workspaces"`
	Total      int          `json:"total"`
}

type wsListItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Directory       string `json:"directory"`
	Status          string `json:"status"`
	PrimaryLanguage string `json:"primaryLanguage"`
	RepoType        string `json:"repoType,omitempty"`
}

type wsInfoReq struct {
	ID        string `json:"id"`
	Directory string `json:"directory"`
}

type wsRegisterReq struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Directory         string   `json:"directory"`
	Description       string   `json:"description,omitempty"`
	PrimaryLanguage   string   `json:"primaryLanguage,omitempty"`
	TechStack         []string `json:"techStack,omitempty"`
	DeployTarget      string   `json:"deployTarget,omitempty"`
	RepoType          string   `json:"repoType,omitempty"`
	WorkspaceType     string   `json:"workspaceType,omitempty"`
	ADOOrg            string   `json:"adoOrg,omitempty"`
	ADOProject        string   `json:"adoProject,omitempty"`
	ADORepoID         string   `json:"adoRepoId,omitempty"`
	GitRoot           string   `json:"gitRoot,omitempty"`
	VaultRel          string   `json:"vaultRel,omitempty"`
	ParentWorkspaceID string   `json:"parentWorkspaceId,omitempty"`
}

type wsUpdateReq struct {
	ID                string   `json:"id"`
	Name              string   `json:"name,omitempty"`
	Directory         string   `json:"directory,omitempty"`
	Description       string   `json:"description,omitempty"`
	PrimaryLanguage   string   `json:"primaryLanguage,omitempty"`
	TechStack         []string `json:"techStack,omitempty"`
	AddTech           string   `json:"addTech,omitempty"`
	RemoveTech        string   `json:"removeTech,omitempty"`
	DeployTarget      string   `json:"deployTarget,omitempty"`
	RepoType          string   `json:"repoType,omitempty"`
	WorkspaceType     string   `json:"workspaceType,omitempty"`
	ADOOrg            string   `json:"adoOrg,omitempty"`
	ADOProject        string   `json:"adoProject,omitempty"`
	ADORepoID         string   `json:"adoRepoId,omitempty"`
	GitRoot           string   `json:"gitRoot,omitempty"`
	VaultRel          string   `json:"vaultRel,omitempty"`
	Status            string   `json:"status,omitempty"`
	ParentWorkspaceID string   `json:"parentWorkspaceId,omitempty"`
	// CardPolicy is v1 or v2 (EP-GROOMING-DETERMINISM). A pointer: absent (nil) changes nothing, "" is refused.
	CardPolicy *string `json:"card_policy,omitempty"`
}

type wsLinkReq struct {
	Action      string `json:"action"`
	SourceID    string `json:"sourceId,omitempty"`
	TargetID    string `json:"targetId,omitempty"`
	DepType     string `json:"depType,omitempty"`
	Description string `json:"description,omitempty"`
}

type wsRenameReq struct {
	OldID string `json:"oldId"`
	NewID string `json:"newId"`
}

type wsEnvReq struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

type wsContextReq struct {
	ID      string                 `json:"id"`
	Context map[string]interface{} `json:"context,omitempty"`
}

type wsActiveEnvReq struct {
	ID  string `json:"id"`
	Env string `json:"env"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *WorkspaceHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	list, err := h.svc.List(r.Context(), status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]wsListItem, 0, len(list))
	for _, ws := range list {
		items = append(items, wsListItem{
			ID: ws.ID.String(), Name: ws.Name, Directory: ws.Directory,
			Status: string(ws.Status), PrimaryLanguage: ws.PrimaryLanguage,
			RepoType: string(ws.RepoType),
		})
	}
	writeJSON(w, http.StatusOK, wsListResp{Workspaces: items, Total: len(items)})
}

func (h *WorkspaceHandlers) handleResolve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}
	list, err := h.svc.Resolve(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]wsListItem, 0, len(list))
	for _, ws := range list {
		items = append(items, wsListItem{
			ID: ws.ID.String(), Name: ws.Name, Directory: ws.Directory,
			Status: string(ws.Status), PrimaryLanguage: ws.PrimaryLanguage,
			RepoType: string(ws.RepoType),
		})
	}
	writeJSON(w, http.StatusOK, wsResolveResp{Workspaces: items, Total: len(items)})
}

func (h *WorkspaceHandlers) handleInfo(w http.ResponseWriter, r *http.Request) {
	var req wsInfoReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" && req.Directory == "" {
		writeError(w, http.StatusBadRequest, "id or directory is required")
		return
	}
	ws, err := h.svc.GetInfo(r.Context(), req.ID, req.Directory)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

func (h *WorkspaceHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req wsRegisterReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Name == "" || req.Directory == "" {
		writeError(w, http.StatusBadRequest, "id, name, and directory are required")
		return
	}
	ws, err := h.svc.Register(r.Context(), req.ID, req.Name, req.Directory)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Apply optional fields if provided.
	if req.Description != "" || req.PrimaryLanguage != "" || req.TechStack != nil ||
		req.DeployTarget != "" || req.RepoType != "" {
		ws, err = h.svc.UpdateFields(r.Context(), req.ID, "", req.Description,
			req.PrimaryLanguage, req.TechStack,
			workspace.DeployTarget(req.DeployTarget), workspace.RepoType(req.RepoType))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if req.WorkspaceType != "" || req.ADOOrg != "" || req.ADOProject != "" || req.ADORepoID != "" || req.ParentWorkspaceID != "" {
		ws, err = h.svc.SetGitCoords(r.Context(), req.ID,
			workspace.WorkspaceType(req.WorkspaceType), req.ADOOrg, req.ADOProject, req.ADORepoID, req.ParentWorkspaceID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.GitRoot != "" {
		ws, err = h.svc.SetGitRoot(r.Context(), req.ID, req.GitRoot)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.VaultRel != "" {
		ws, err = h.svc.SetVaultRel(r.Context(), req.ID, req.VaultRel)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// Seed card-ID sequence for the new workspace (CD-632 T04).
	// ON CONFLICT DO NOTHING makes this idempotent on re-register.
	// Decision: log+continue — a sequence-seed failure is non-fatal for workspace
	// registration itself; the workspace record is already persisted above. A real
	// error (missing table, constraint violation other than conflict) is surfaced
	// via slog.Error so ops can diagnose without breaking the caller.
	if h.pool != nil {
		prefix := derivePrefix(req.Name)
		if _, err := h.pool.Exec(r.Context(),
			`INSERT INTO workspace_sequences (workspace_id, prefix, next_val)
			 VALUES ($1, $2, 1)
			 ON CONFLICT (workspace_id) DO NOTHING`,
			req.ID, prefix,
		); err != nil {
			slog.Error("workspace register: seed sequence failed", "workspace_id", req.ID, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, ws)

}

func (h *WorkspaceHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req wsUpdateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	policy, perr := parseCardPolicyField(req.CardPolicy) // checked first: a bad value changes nothing
	if perr != nil {
		writeError(w, http.StatusBadRequest, perr.Error())
		return
	}
	techStack, err := resolveTechStack(r.Context(), h.svc, req.ID, req.TechStack, req.AddTech, req.RemoveTech)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	ws, err := h.svc.UpdateFields(r.Context(), req.ID, req.Name, req.Description,
		req.PrimaryLanguage, techStack,
		workspace.DeployTarget(req.DeployTarget), workspace.RepoType(req.RepoType))
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	if req.WorkspaceType != "" || req.ADOOrg != "" || req.ADOProject != "" || req.ADORepoID != "" || req.ParentWorkspaceID != "" {
		ws, err = h.svc.SetGitCoords(r.Context(), req.ID,
			workspace.WorkspaceType(req.WorkspaceType), req.ADOOrg, req.ADOProject, req.ADORepoID, req.ParentWorkspaceID)
		if err != nil {
			writeError(w, wsErrStatus(err), err.Error())
			return
		}
	}
	if req.Directory != "" {
		ws, err = h.svc.Relocate(r.Context(), req.ID, req.Directory, req.GitRoot)
		if err != nil {
			writeError(w, relocateErrStatus(err), err.Error())
			return
		}
	}
	if req.GitRoot != "" && req.Directory == "" {
		ws, err = h.svc.SetGitRoot(r.Context(), req.ID, req.GitRoot)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.VaultRel != "" {
		ws, err = h.svc.SetVaultRel(r.Context(), req.ID, req.VaultRel)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Status != "" {
		switch workspace.WorkspaceStatus(req.Status) {
		case workspace.StatusArchived:
			err = h.svc.Archive(r.Context(), req.ID)
		case workspace.StatusActive:
			err = h.svc.Activate(r.Context(), req.ID)
		default:
			writeError(w, http.StatusBadRequest,
				fmt.Sprintf("status must be %q or %q, got %q", workspace.StatusActive, workspace.StatusArchived, req.Status))
			return
		}
		if err != nil {
			writeError(w, wsErrStatus(err), err.Error())
			return
		}
		ws, err = h.svc.GetInfo(r.Context(), req.ID, "")
		if err != nil {
			writeError(w, wsErrStatus(err), err.Error())
			return
		}
	}
	if policy != nil {
		if ws, err = h.svc.SetCardPolicy(r.Context(), req.ID, *policy); err != nil {
			writeError(w, wsErrStatus(err), err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, ws)
}

func (h *WorkspaceHandlers) handleLink(w http.ResponseWriter, r *http.Request) {
	var req wsLinkReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Action == "" {
		writeError(w, http.StatusBadRequest, "action is required")
		return
	}
	deps, err := h.svc.Link(r.Context(), req.Action, req.SourceID, req.TargetID, req.DepType, req.Description)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "deps": deps})
}

func (h *WorkspaceHandlers) handleRename(w http.ResponseWriter, r *http.Request) {
	var req wsRenameReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.OldID == "" || req.NewID == "" {
		writeError(w, http.StatusBadRequest, "oldId and newId are required")
		return
	}
	if err := h.svc.Rename(r.Context(), req.OldID, req.NewID); err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"oldId": req.OldID, "newId": req.NewID})
}

func (h *WorkspaceHandlers) handleGetContext(w http.ResponseWriter, r *http.Request) {
	var req wsContextReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	ctx, err := h.svc.GetContext(r.Context(), req.ID)
	if err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctx)
}

func (h *WorkspaceHandlers) handleSetContext(w http.ResponseWriter, r *http.Request) {
	var req wsContextReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.SetContext(r.Context(), req.ID, req.Context); err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true)
}

func (h *WorkspaceHandlers) handleSetEnv(w http.ResponseWriter, r *http.Request) {
	var req wsEnvReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Key == "" {
		writeError(w, http.StatusBadRequest, "id and key are required")
		return
	}
	if err := h.svc.SetEnv(r.Context(), req.ID, req.Key, req.Value); err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true)
}

func (h *WorkspaceHandlers) handleUnsetEnv(w http.ResponseWriter, r *http.Request) {
	var req wsEnvReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Key == "" {
		writeError(w, http.StatusBadRequest, "id and key are required")
		return
	}
	if err := h.svc.UnsetEnv(r.Context(), req.ID, req.Key); err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true)
}

func (h *WorkspaceHandlers) handleSetActiveEnv(w http.ResponseWriter, r *http.Request) {
	var req wsActiveEnvReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Env == "" {
		writeError(w, http.StatusBadRequest, "id and env are required")
		return
	}
	if err := h.svc.SetActiveEnv(r.Context(), req.ID, req.Env); err != nil {
		writeError(w, wsErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true)
}

// resolveTechStack computes the final tech stack to pass to UpdateFields.
// If addTech or removeTech is set, the current workspace is fetched and the
// operation is applied (dedup for add, filter for remove). If only techStack
// is provided it is used as-is (replace). If none are set, nil is returned
// so UpdateFields leaves the existing tech stack unchanged.
func resolveTechStack(ctx context.Context, svc *appworkspace.WorkspaceService, id string,
	explicit []string, addTech, removeTech string) ([]string, error) {
	if addTech == "" && removeTech == "" {
		return explicit, nil
	}
	current, err := svc.GetInfo(ctx, id, "")
	if err != nil {
		return nil, err
	}
	merged := make([]string, len(current.TechStack))
	copy(merged, current.TechStack)
	if addTech != "" {
		found := false
		for _, t := range merged {
			if t == addTech {
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, addTech)
		}
	}
	if removeTech != "" {
		filtered := merged[:0]
		for _, t := range merged {
			if t != removeTech {
				filtered = append(filtered, t)
			}
		}
		merged = filtered
	}
	return merged, nil
}
