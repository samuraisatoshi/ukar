package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// RAGIndexJobPort is the minimal port consumed by DomainMapRAGIndexHandlers.
// It is satisfied by *dmapp.RAGIndexJobManager.
type RAGIndexJobPort interface {
	// Start initiates a background reindex for workspaceID. Returns the initial
	// job view and created=true when a new job was started; created=false when a
	// job was already running (regardless of force). Returns
	// domainmap.ErrReindexRateLimited when the cooldown has not elapsed and
	// force is false.
	Start(ctx context.Context, workspaceID string, force bool) (dmapp.RAGIndexJobView, bool, error)
	// Status returns a snapshot of the requested job. Lookup is by jobID when
	// non-empty, otherwise by the last job for workspaceID. Returns (zero, false)
	// when no matching job exists.
	Status(jobID, workspaceID string) (dmapp.RAGIndexJobView, bool)
}

// DeltaStatusPort returns live incremental RAG queue status for a workspace.
type DeltaStatusPort interface {
	Status(workspaceID string) dmapp.DeltaQueueStatus
}

// DomainMapRAGIndexHandlers exposes the async reindex endpoints:
//   - POST /tools/domainmap.rag-index        — start a background reindex
//   - POST /tools/domainmap.rag-index-status — poll job status
//   - POST /tools/domainmap.delta-status     — inspect incremental delta queue lag
type DomainMapRAGIndexHandlers struct {
	jobs        RAGIndexJobPort
	deltaStatus DeltaStatusPort
}

// NewDomainMapRAGIndexHandlers constructs DomainMapRAGIndexHandlers.
// jobs must not be nil.
func NewDomainMapRAGIndexHandlers(jobs RAGIndexJobPort) *DomainMapRAGIndexHandlers {
	return &DomainMapRAGIndexHandlers{jobs: jobs}
}

// WithDeltaStatus attaches an optional DeltaStatusPort to expose incremental queue lag.
func (h *DomainMapRAGIndexHandlers) WithDeltaStatus(p DeltaStatusPort) *DomainMapRAGIndexHandlers {
	h.deltaStatus = p
	return h
}

// Register attaches rag-index and delta-status endpoints to mux.
func (h *DomainMapRAGIndexHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.rag-index", h.handleRAGIndex)
	mux.HandleFunc("POST /tools/domainmap.rag-index-status", h.handleRAGIndexStatus)
	mux.HandleFunc("POST /tools/domainmap.delta-status", h.handleDeltaStatus)
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type dmRAGIndexReq struct {
	WorkspaceID string `json:"workspace_id"`
	// Force bypasses the 1-hour cooldown (never the concurrent-job guard) —
	// e.g. to re-run immediately after a fix to the indexing pipeline itself.
	Force bool `json:"force,omitempty"`
}

// dmRAGIndexResp is the 202 Accepted body for POST /tools/domainmap.rag-index.
type dmRAGIndexResp struct {
	WorkspaceID   string `json:"workspace_id"`
	JobID         string `json:"job_id"`
	TotalEntities int    `json:"total_entities"`
	// Status is "started" when a new job was created, "running" when one was
	// already active for the workspace.
	Status string `json:"status"`
}

type dmRAGIndexStatusReq struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace_id"`
}

// dmRAGIndexStatusResp is the 200 body for POST /tools/domainmap.rag-index-status.
// FinishedAt is omitted when the job is still running (zero time). total counts the
// entities the run indexes, after the orphan skip. skipped_orphan, deleted_stale and
// more_stale are set when the run ends (CD-RAGINDEX-ROOT-SCOPED-PRUNE): the entities left
// out because only a removable orphan layer owns them, the stale corpus chunks removed, and
// whether that cleanup stopped at its cap.
type dmRAGIndexStatusResp struct {
	JobID         string     `json:"job_id"`
	WorkspaceID   string     `json:"workspace_id"`
	Status        string     `json:"status"`
	IndexedCount  int        `json:"indexed_count"`
	Total         int        `json:"total"`
	SkippedOrphan int        `json:"skipped_orphan"`
	DeletedStale  int        `json:"deleted_stale"`
	MoreStale     bool       `json:"more_stale,omitempty"`
	StartedAt     time.Time               `json:"started_at"`
	FinishedAt    *time.Time              `json:"finished_at,omitempty"`
	Error         string                  `json:"error,omitempty"`
	DeltaQueue    *dmapp.DeltaQueueStatus `json:"delta_queue,omitempty"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// handleRAGIndex starts a background reindex for the requested workspace.
//
//   - 400 when workspace_id is empty.
//   - 429 when the 1-hour cooldown has not elapsed and force is not true.
//   - 500 on any other error (detail suppressed per OWASP A09).
//   - 202 on success; status is "started" (new job) or "running" (already active).
func (h *DomainMapRAGIndexHandlers) handleRAGIndex(w http.ResponseWriter, r *http.Request) {
	var req dmRAGIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	view, created, err := h.jobs.Start(r.Context(), req.WorkspaceID, req.Force)
	if err != nil {
		if errors.Is(err, domainmap.ErrReindexRateLimited) {
			httputil.WriteError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	status := "running"
	if created {
		status = "started"
	}

	httputil.WriteJSON(w, http.StatusAccepted, dmRAGIndexResp{
		WorkspaceID:   view.WorkspaceID,
		JobID:         view.JobID,
		TotalEntities: view.Total,
		Status:        status,
	})
}

// handleRAGIndexStatus returns the current snapshot of a reindex job.
//
//   - 400 when both job_id and workspace_id are empty.
//   - 404 when no matching job exists.
//   - 200 with job snapshot on success; finished_at is omitted while running.
func (h *DomainMapRAGIndexHandlers) handleRAGIndexStatus(w http.ResponseWriter, r *http.Request) {
	var req dmRAGIndexStatusReq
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

	resp := dmRAGIndexStatusResp{
		JobID:         view.JobID,
		WorkspaceID:   view.WorkspaceID,
		Status:        string(view.Status),
		IndexedCount:  view.IndexedCount,
		Total:         view.Total,
		StartedAt:     view.StartedAt,
		Error:         view.Error,
		SkippedOrphan: view.SkippedOrphan,
		DeletedStale:  view.DeletedStale,
		MoreStale:     view.MoreStale,
	}
	if !view.FinishedAt.IsZero() {
		t := view.FinishedAt
		resp.FinishedAt = &t
	}
	if h.deltaStatus != nil && view.WorkspaceID != "" {
		st := h.deltaStatus.Status(view.WorkspaceID)
		resp.DeltaQueue = &st
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

type dmDeltaStatusReq struct {
	WorkspaceID string `json:"workspace_id"`
}

func (h *DomainMapRAGIndexHandlers) handleDeltaStatus(w http.ResponseWriter, r *http.Request) {
	var req dmDeltaStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.deltaStatus == nil {
		httputil.WriteJSON(w, http.StatusOK, dmapp.DeltaQueueStatus{WorkspaceID: req.WorkspaceID})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, h.deltaStatus.Status(req.WorkspaceID))
}
