package raghttp

// domainmap_analyzeall_async.go — POST /tools/domainmap.analyze-all-async and
// POST /tools/domainmap.analyze-all-status. Async counterpart to
// domainmap.analyze-all (domainmap_analyzeall.go): resolves targets via the
// shared resolveAnalyzeAllTargets helper (identical validation/confinement
// to the sync path), then hands them to AnalyzeAllJobManager, which runs the
// same sequential per-target loop in a background goroutine instead of
// blocking the HTTP response — the fix for domainmap.analyze-all timing out
// on large/multi-root workspaces (CD-DOMAINMAP-ANALYZE-ALL-ASYNC), mirroring
// the analyze-async/analyze-status pattern CD-726 already shipped for
// single-root analyze. A NEW tool, not a behaviour change to analyze-all:
// existing callers of the synchronous endpoint are unaffected.

import (
	"context"
	"errors"
	"net/http"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// analyzeAllJobPort is the minimal port consumed by
// DomainMapAnalyzeAllJobHandlers. Satisfied by *dmapp.AnalyzeAllJobManager;
// an interface (rather than the concrete type) so handler tests can inject a
// fake, same convention as analyzeJobPort in domainmap_analyzejob.go.
type analyzeAllJobPort interface {
	Start(ctx context.Context, workspaceID string, targets []dmapp.AnalyzeAllTarget) (dmapp.AnalyzeAllJobView, bool, error)
	Status(jobID, workspaceID string) (dmapp.AnalyzeAllJobView, bool)
}

// DomainMapAnalyzeAllJobHandlers exposes the async analyze-all endpoints:
//   - POST /tools/domainmap.analyze-all-async  — start a background batch
//   - POST /tools/domainmap.analyze-all-status — poll batch status
type DomainMapAnalyzeAllJobHandlers struct {
	jobs        analyzeAllJobPort
	wsRepo      wsdomain.WorkspaceRepository
	analyzeBase string
	rootSvc     *dmapp.DomainRootService
}

// NewDomainMapAnalyzeAllJobHandlers constructs DomainMapAnalyzeAllJobHandlers.
// jobs must not be nil.
func NewDomainMapAnalyzeAllJobHandlers(
	jobs analyzeAllJobPort,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
	rootSvc *dmapp.DomainRootService,
) *DomainMapAnalyzeAllJobHandlers {
	return &DomainMapAnalyzeAllJobHandlers{
		jobs:        jobs,
		wsRepo:      wsRepo,
		analyzeBase: analyzeBase,
		rootSvc:     rootSvc,
	}
}

// Register attaches both analyze-all-async endpoints to mux.
func (h *DomainMapAnalyzeAllJobHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.analyze-all-async", h.handleAnalyzeAllAsync)
	mux.HandleFunc("POST /tools/domainmap.analyze-all-status", h.handleAnalyzeAllStatus)
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type dmAnalyzeAllAsyncReq struct {
	WorkspaceID string   `json:"workspace_id"`
	Modes       []string `json:"modes,omitempty"`
}

// dmAnalyzeAllAsyncResp is the 202 Accepted body.
type dmAnalyzeAllAsyncResp struct {
	WorkspaceID string `json:"workspace_id"`
	JobID       string `json:"job_id"`
	// Status is "started" when a new batch was created, "running" when one
	// was already active for the workspace.
	Status string `json:"status"`
}

type dmAnalyzeAllStatusReq struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace_id"`
}

type dmAnalyzeAllStatusItem struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	Language      string `json:"language,omitempty"`
	Mode          string `json:"mode"`
	EntityCount   int    `json:"entity_count,omitempty"`
	RelationCount int    `json:"relation_count,omitempty"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
}

// dmAnalyzeAllStatusResp is the 200 body for analyze-all-status. Results
// accumulates as each target finishes, so a mid-run poll sees partial
// progress rather than an all-or-nothing result.
type dmAnalyzeAllStatusResp struct {
	JobID       string                   `json:"job_id"`
	WorkspaceID string                   `json:"workspace_id"`
	Status      string                   `json:"status"`
	Results     []dmAnalyzeAllStatusItem `json:"results"`
	StartedAt   time.Time                `json:"started_at"`
	FinishedAt  *time.Time               `json:"finished_at,omitempty"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleAnalyzeAllAsync resolves targets (identical to handleAnalyzeAll —
// shared resolveAnalyzeAllTargets) and starts a background batch.
//
//   - 400/500 per resolveAnalyzeAllTargets's own status mapping.
//   - 202 on success; status is "started" (new batch) or "running" (already
//     active for this workspace).
func (h *DomainMapAnalyzeAllJobHandlers) handleAnalyzeAllAsync(w http.ResponseWriter, r *http.Request) {
	var req dmAnalyzeAllAsyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	resolved, status, errMsg := resolveAnalyzeAllTargets(r.Context(), h.rootSvc, h.wsRepo, h.analyzeBase, req.WorkspaceID, req.Modes)
	if status != 0 {
		httputil.WriteError(w, status, errMsg)
		return
	}

	targets := make([]dmapp.AnalyzeAllTarget, 0, len(resolved))
	for _, tg := range resolved {
		targets = append(targets, dmapp.AnalyzeAllTarget{
			Name: tg.Name, Root: tg.Root, Language: tg.Language, Mode: tg.Mode,
			IgnorePatterns: tg.IgnorePatterns, ResolveError: tg.ResolveError,
		})
	}

	view, created, err := h.jobs.Start(r.Context(), req.WorkspaceID, targets)
	if err != nil {
		if errors.Is(err, dmapp.ErrJobCapacity) {
			writeCapacityRefusal(w, req.WorkspaceID)
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "analyze-all job failed to start")
		return
	}

	jobStatus := "running"
	if created {
		jobStatus = "started"
	}

	httputil.WriteJSON(w, http.StatusAccepted, dmAnalyzeAllAsyncResp{
		WorkspaceID: view.WorkspaceID,
		JobID:       view.JobID,
		Status:      jobStatus,
	})
}

// handleAnalyzeAllStatus returns the current snapshot of a batch job.
//
//   - 400 when both job_id and workspace_id are empty.
//   - 404 when no matching batch exists.
//   - 200 with the batch snapshot on success; finished_at is omitted while running.
func (h *DomainMapAnalyzeAllJobHandlers) handleAnalyzeAllStatus(w http.ResponseWriter, r *http.Request) {
	var req dmAnalyzeAllStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" && req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id or workspace_id is required")
		return
	}

	view, ok := h.jobs.Status(req.JobID, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}

	results := make([]dmAnalyzeAllStatusItem, 0, len(view.Results))
	for _, res := range view.Results {
		results = append(results, dmAnalyzeAllStatusItem{
			Name: res.Name, Path: res.Root, Language: res.Language, Mode: string(res.Mode),
			EntityCount: res.EntityCount, RelationCount: res.RelationCount,
			Status: res.Status, Error: res.Error,
		})
	}

	resp := dmAnalyzeAllStatusResp{
		JobID:       view.JobID,
		WorkspaceID: view.WorkspaceID,
		Status:      string(view.Status),
		Results:     results,
		StartedAt:   view.StartedAt,
	}
	if !view.FinishedAt.IsZero() {
		t := view.FinishedAt
		resp.FinishedAt = &t
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}
