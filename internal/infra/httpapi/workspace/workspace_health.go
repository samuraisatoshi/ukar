package wshttp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

// WorkspaceHealthSvc is the minimal port consumed by WorkspaceHealthHandlers.
// Implementations live in internal/app/workspacehealth.
type WorkspaceHealthSvc interface {
	// GetDeployHealth returns the workspace node + dependency graph edges.
	// Returns ErrWorkspaceNotFound when workspaceID is unknown.
	GetDeployHealth(ctx context.Context, workspaceID string) (DeployHealthResult, error)

	// GetHealthSpecs returns circuit-breaker state and last degradation event.
	GetHealthSpecs(ctx context.Context, workspaceID string) (HealthSpecsResult, error)

	// GetDependencies returns workspaces this workspace depends on.
	GetDependencies(ctx context.Context, workspaceID string) ([]WorkspaceRef, error)

	// GetDependents returns workspaces that depend on this workspace.
	GetDependents(ctx context.Context, workspaceID string) ([]WorkspaceRef, error)
}

// DeployHealthResult carries the probe-ready health snapshot.
type DeployHealthResult struct {
	WorkspaceID   string                           `json:"workspace_id"`
	OverallStatus workspacehealth.HealthStatus     `json:"overall_status"`
	DepGraph      []workspacehealth.DependencyEdge `json:"dep_graph"`
}

// HealthSpecsResult carries circuit-breaker and degradation metadata.
type HealthSpecsResult struct {
	WorkspaceID       string                  `json:"workspace_id"`
	CircuitState      workspacehealth.CBState `json:"circuit_state"`
	Failures          int                     `json:"failures"`
	Threshold         int                     `json:"threshold"`
	DegradedPaths     []string                `json:"degraded_paths"`
	LastDegradationAt *time.Time              `json:"last_degradation_at,omitempty"`
}

// WorkspaceRef is a slim workspace node projection.
type WorkspaceRef struct {
	ID     string                       `json:"id"`
	Name   string                       `json:"name"`
	Status workspacehealth.HealthStatus `json:"status"`
}

// WorkspaceHealthHandlers exposes 4 workspace health MCP tools.
type WorkspaceHealthHandlers struct{ svc WorkspaceHealthSvc }

// NewWorkspaceHealthHandlers constructs WorkspaceHealthHandlers.
func NewWorkspaceHealthHandlers(svc WorkspaceHealthSvc) *WorkspaceHealthHandlers {
	return &WorkspaceHealthHandlers{svc: svc}
}

// Register attaches all 4 endpoints to mux.
func (h *WorkspaceHealthHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace-deploy-health", h.handleDeployHealth)
	mux.HandleFunc("POST /tools/health-specs", h.handleHealthSpecs)
	mux.HandleFunc("POST /tools/workspaces-i-depend-on", h.handleIDependOn)
	mux.HandleFunc("POST /tools/workspaces-depending-on-me", h.handleDependOnMe)
}

// ── request / response types ──────────────────────────────────────────────────

type whWorkspaceReq struct {
	WorkspaceID string `json:"workspace_id"`
}

type whDeployHealthResp struct {
	DeployHealthResult
}

type whHealthSpecsResp struct {
	HealthSpecsResult
}

type whDepsResp struct {
	WorkspaceID  string         `json:"workspace_id"`
	Dependencies []WorkspaceRef `json:"dependencies"`
}

type whDependentsResp struct {
	WorkspaceID string         `json:"workspace_id"`
	Dependents  []WorkspaceRef `json:"dependents"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *WorkspaceHealthHandlers) handleDeployHealth(w http.ResponseWriter, r *http.Request) {
	var req whWorkspaceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	result, err := h.svc.GetDeployHealth(r.Context(), req.WorkspaceID)
	if err != nil {
		whHandleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, whDeployHealthResp{result})
}

func (h *WorkspaceHealthHandlers) handleHealthSpecs(w http.ResponseWriter, r *http.Request) {
	var req whWorkspaceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	result, err := h.svc.GetHealthSpecs(r.Context(), req.WorkspaceID)
	if err != nil {
		whHandleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, whHealthSpecsResp{result})
}

func (h *WorkspaceHealthHandlers) handleIDependOn(w http.ResponseWriter, r *http.Request) {
	var req whWorkspaceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	deps, err := h.svc.GetDependencies(r.Context(), req.WorkspaceID)
	if err != nil {
		whHandleErr(w, err)
		return
	}
	if deps == nil {
		deps = []WorkspaceRef{}
	}
	writeJSON(w, http.StatusOK, whDepsResp{WorkspaceID: req.WorkspaceID, Dependencies: deps})
}

func (h *WorkspaceHealthHandlers) handleDependOnMe(w http.ResponseWriter, r *http.Request) {
	var req whWorkspaceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	dependents, err := h.svc.GetDependents(r.Context(), req.WorkspaceID)
	if err != nil {
		whHandleErr(w, err)
		return
	}
	if dependents == nil {
		dependents = []WorkspaceRef{}
	}
	writeJSON(w, http.StatusOK, whDependentsResp{WorkspaceID: req.WorkspaceID, Dependents: dependents})
}

// whHandleErr maps domain errors to HTTP status codes.
func whHandleErr(w http.ResponseWriter, err error) {
	if errors.Is(err, workspacehealth.ErrWorkspaceNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}
