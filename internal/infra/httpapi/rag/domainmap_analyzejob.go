package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// analyzeJobPort is the minimal port consumed by DomainMapAnalyzeJobHandlers.
// It is satisfied by *dmapp.AnalyzeJobManager.
type analyzeJobPort interface {
	// Start initiates a background analyze for workspaceID with the given opts.
	// Returns the initial job view and created=true when a new job was started;
	// created=false when a job was already running for the workspace.
	Start(ctx context.Context, workspaceID string, opts domainmap.ExtractOptions) (dmapp.AnalyzeJobView, bool, error)
	// Status returns a snapshot of the requested job. Lookup is by jobID when
	// non-empty, otherwise by the last job for workspaceID. Returns (zero, false)
	// when no matching job exists.
	Status(jobID, workspaceID string) (dmapp.AnalyzeJobView, bool)
}

// DomainMapAnalyzeJobHandlers exposes the async analyze endpoints:
//   - POST /tools/domainmap.analyze-async  — start a background analyze
//   - POST /tools/domainmap.analyze-status — poll job status
type DomainMapAnalyzeJobHandlers struct {
	jobs        analyzeJobPort
	wsRepo      wsdomain.WorkspaceRepository
	analyzeBase string
	rootSvc     *dmapp.DomainRootService
}

// NewDomainMapAnalyzeJobHandlers constructs DomainMapAnalyzeJobHandlers.
// jobs must not be nil. rootSvc may be nil (root_name resolution then
// returns a 400, matching handleAnalyze's behaviour when its own rootSvc is nil).
func NewDomainMapAnalyzeJobHandlers(
	jobs analyzeJobPort,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
	rootSvc *dmapp.DomainRootService,
) *DomainMapAnalyzeJobHandlers {
	return &DomainMapAnalyzeJobHandlers{
		jobs:        jobs,
		wsRepo:      wsRepo,
		analyzeBase: analyzeBase,
		rootSvc:     rootSvc,
	}
}

// Register attaches both analyze-async endpoints to mux.
func (h *DomainMapAnalyzeJobHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.analyze-async", h.handleAnalyzeAsync)
	mux.HandleFunc("POST /tools/domainmap.analyze-status", h.handleAnalyzeStatus)
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type dmAnalyzeAsyncReq struct {
	WorkspaceID string `json:"workspace_id"`
	Root        string `json:"root"`
	RootName    string `json:"root_name"`
	Mode        string `json:"mode"`
	Language    string `json:"language"`
}

// dmAnalyzeAsyncResp is the 202 Accepted body for POST /tools/domainmap.analyze-async.
type dmAnalyzeAsyncResp struct {
	WorkspaceID string `json:"workspace_id"`
	JobID       string `json:"job_id"`
	// Status is "started" when a new job was created, "running" when one was
	// already active for the workspace.
	Status string `json:"status"`
}

type dmAnalyzeStatusReq struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace_id"`
}

// dmAnalyzeStatusResp is the 200 body for POST /tools/domainmap.analyze-status.
// FinishedAt is omitted when the job is still running (zero time).
type dmAnalyzeStatusResp struct {
	JobID         string     `json:"job_id"`
	WorkspaceID   string     `json:"workspace_id"`
	Status        string     `json:"status"`
	EntityCount   int        `json:"entity_count"`
	RelationCount int        `json:"relation_count"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	Error         string     `json:"error,omitempty"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleAnalyzeAsync starts a background analyze for the requested workspace.
// Options are resolved via the shared resolveAnalyzeOptions (root_name,
// registry-by-path Language inheritance, mode validation, confineRoot) —
// CD-DOMAINMAP-ANALYZE-CALLER-PARITY: this used to build ExtractOptions
// independently from handleAnalyze and drifted (no root_name support, no
// Language inheritance, no mode validation).
//
//   - 400 when workspace_id is empty or root/mode cannot be resolved.
//   - 500 on any other error (detail suppressed per OWASP A09).
//   - 202 on success; status is "started" (new job) or "running" (already active).
func (h *DomainMapAnalyzeJobHandlers) handleAnalyzeAsync(w http.ResponseWriter, r *http.Request) {
	var req dmAnalyzeAsyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	opts, status, errMsg := resolveAnalyzeOptions(r.Context(), h.wsRepo, h.rootSvc, h.analyzeBase,
		req.WorkspaceID, req.Root, req.RootName, req.Language, req.Mode)
	if status != 0 {
		httputil.WriteError(w, status, errMsg)
		return
	}

	view, created, err := h.jobs.Start(r.Context(), req.WorkspaceID, opts)
	if err != nil {
		if errors.Is(err, dmapp.ErrJobCapacity) {
			writeCapacityRefusal(w, req.WorkspaceID)
			return
		}
		// Detail suppressed per the doc above (OWASP A09) — err.Error() must
		// never reach the client raw.
		httputil.WriteError(w, http.StatusInternalServerError, "analyze job failed to start")
		return
	}

	jobStatus := "running"
	if created {
		jobStatus = "started"
	}

	httputil.WriteJSON(w, http.StatusAccepted, dmAnalyzeAsyncResp{
		WorkspaceID: view.WorkspaceID,
		JobID:       view.JobID,
		Status:      jobStatus,
	})
}

// handleAnalyzeStatus returns the current snapshot of an analyze job.
//
//   - 400 when both job_id and workspace_id are empty.
//   - 404 when no matching job exists.
//   - 200 with job snapshot on success; finished_at is omitted while running.
func (h *DomainMapAnalyzeJobHandlers) handleAnalyzeStatus(w http.ResponseWriter, r *http.Request) {
	var req dmAnalyzeStatusReq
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

	resp := dmAnalyzeStatusResp{
		JobID:         view.JobID,
		WorkspaceID:   view.WorkspaceID,
		Status:        string(view.Status),
		EntityCount:   view.EntityCount,
		RelationCount: view.RelationCount,
		StartedAt:     view.StartedAt,
		Error:         view.Error,
	}
	if !view.FinishedAt.IsZero() {
		t := view.FinishedAt
		resp.FinishedAt = &t
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

// capacityRetryAfterSeconds is the retry hint sent with a capacity refusal: a
// hint, not a schedule. See 12-Scope-Docs/CD-DOMAINMAP-ASYNC-CAP-SKIP-SILENT.md.
const capacityRetryAfterSeconds = 30

// dmCapacityResp is the 429 body for an async start refused at fleet capacity.
type dmCapacityResp struct {
	Error             string `json:"error"`
	WorkspaceID       string `json:"workspace_id"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
}

// writeCapacityRefusal answers 429: the Retry-After header is authoritative and
// the body repeats the same value; the workspace id is always present.
func writeCapacityRefusal(w http.ResponseWriter, workspaceID string) {
	w.Header().Set("Retry-After", strconv.Itoa(capacityRetryAfterSeconds))
	httputil.WriteJSON(w, http.StatusTooManyRequests, dmCapacityResp{
		Error:             "analysis capacity reached; retry later",
		WorkspaceID:       workspaceID,
		RetryAfterSeconds: capacityRetryAfterSeconds,
	})
}
