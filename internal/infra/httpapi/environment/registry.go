// Package envhttp exposes the durable environment registry (CD-1259, EP-121 W7) as MCP
// tools: environment.registry-list/reap/claim/release. These are the control plane an
// agent uses after a restart to discover which environments exist, whose they are, and
// whether they are orphaned — then reuse or reap them. All routes are workspace-scoped
// via the X-Ukar-Workspace header (falling back to a body workspace_id, then boot default).
package envhttp

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// Probe reports the env ids currently live in a repo root (envprobe.Probe satisfies it),
// the reconciliation source of truth. Optional — a nil probe lists without orphan detection.
type Probe interface {
	LiveEnvIDs(repoRoot string) (map[string]bool, error)
}

// RegistryHandlers serves the environment.registry-* tools over a Registry. wsRepo
// resolves a workspace to its repo root for reconciliation; both it and probe may be nil.
type RegistryHandlers struct {
	reg    *envregistry.Registry
	probe  Probe
	wsRepo wsdomain.WorkspaceRepository
	bootWS string
}

// NewRegistryHandlers constructs the handlers.
func NewRegistryHandlers(reg *envregistry.Registry, probe Probe, wsRepo wsdomain.WorkspaceRepository, bootWS string) *RegistryHandlers {
	return &RegistryHandlers{reg: reg, probe: probe, wsRepo: wsRepo, bootWS: bootWS}
}

// Register mounts the four registry routes on mux.
func (h *RegistryHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/environment.registry-list", h.handleList)
	mux.HandleFunc("POST /tools/environment.registry-reap", h.handleReap)
	mux.HandleFunc("POST /tools/environment.registry-claim", h.handleClaim)
	mux.HandleFunc("POST /tools/environment.registry-release", h.handleRelease)
}

// effectiveWS binds the request to a workspace: X-Ukar-Workspace header, else a body
// workspace_id, else the boot default.
func (h *RegistryHandlers) effectiveWS(r *http.Request, bodyWS string) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	if bodyWS != "" {
		return bodyWS
	}
	return h.bootWS
}

// handleList reconciles against the runtime (best-effort) then returns the filtered rows
// plus any untracked live ids. reconcile defaults to true; a probe/repo-root failure
// skips reconciliation (an incomplete truth would wrongly orphan live environments) but
// still lists the durable rows.
func (h *RegistryHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID   string `json:"workspace_id"`
		Owner         string `json:"owner"`
		State         string `json:"state"`
		MinAgeMinutes int    `json:"min_age_minutes"`
		Reconcile     *bool  `json:"reconcile"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := h.effectiveWS(r, req.WorkspaceID)

	var untracked []string
	reconciled := false
	if (req.Reconcile == nil || *req.Reconcile) && h.probe != nil {
		if repoRoot, ok := h.resolveRepoRoot(r.Context(), ws); ok {
			if live, err := h.probe.LiveEnvIDs(repoRoot); err != nil {
				slog.Warn("environment.registry-list: runtime probe failed; skipping reconcile", "workspace", ws, "err", err)
			} else {
				untracked = h.reg.Reconcile(live, ws)
				reconciled = true
			}
		}
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"environments": h.reg.List(envregistry.Filter{
			WorkspaceID: ws,
			Owner:       req.Owner,
			State:       envregistry.State(req.State),
			MinAge:      time.Duration(req.MinAgeMinutes) * time.Minute,
		}),
		"untracked":  untracked,
		"reconciled": reconciled,
	})
}

// handleReap garbage-collects rows by state/age (absorbs CD-1256). Default states are
// orphan+released; scoped to the effective workspace.
func (h *RegistryHandlers) handleReap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID      string   `json:"workspace_id"`
		States           []string `json:"states"`
		OlderThanMinutes int      `json:"older_than_minutes"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	states := []envregistry.State{envregistry.StateOrphan, envregistry.StateReleased}
	if len(req.States) > 0 {
		states = make([]envregistry.State, 0, len(req.States))
		for _, s := range req.States {
			states = append(states, envregistry.State(s))
		}
	}
	reaped := h.reg.Reap(envregistry.ReapPolicy{
		States:      states,
		OlderThan:   time.Duration(req.OlderThanMinutes) * time.Minute,
		WorkspaceID: h.effectiveWS(r, req.WorkspaceID),
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"reaped": reaped})
}

// handleClaim reassigns ownership of an environment (e.g. an agent adopting an orphan
// after a restart). 404 when env_id is unknown.
func (h *RegistryHandlers) handleClaim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnvID     string `json:"env_id"`
		Owner     string `json:"owner"`
		OwnerKind string `json:"owner_kind"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.EnvID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env_id is required")
		return
	}
	if !h.reg.Claim(req.EnvID, req.Owner, req.OwnerKind) {
		httputil.WriteError(w, http.StatusNotFound, "environment not found: "+req.EnvID)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"claimed": req.EnvID, "owner": req.Owner})
}

// handleRelease drops an environment row (registry-release). Idempotent — releasing an
// unknown id succeeds, clearing any stale durable row.
func (h *RegistryHandlers) handleRelease(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnvID string `json:"env_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.EnvID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env_id is required")
		return
	}
	h.reg.Forget(req.EnvID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"released": req.EnvID})
}

// resolveRepoRoot maps a workspace id to its registered directory. Returns ok=false when
// it cannot be resolved (missing repo, unknown workspace) so the caller skips reconcile.
func (h *RegistryHandlers) resolveRepoRoot(ctx context.Context, wsID string) (string, bool) {
	if wsID == "" || h.wsRepo == nil {
		return "", false
	}
	ws, err := h.wsRepo.FindByID(ctx, wsID)
	if err != nil || ws == nil {
		return "", false
	}
	if strings.TrimSpace(ws.GitRoot) == "" && strings.TrimSpace(ws.Directory) == "" {
		return "", false
	}
	repoRoot, err := worktreeinfra.ResolveRepoRoot(ws.GitRoot, ws.Directory)
	if err != nil {
		return "", false
	}
	return repoRoot, true
}
