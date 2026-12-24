// Package runbookhttp exposes the runbook management tools over HTTP (EP-116).
package runbookhttp

import (
	"context"
	"errors"
	"net/http"

	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DeploymentRunSink ingests a finished deployment-runbook run into the deploy
// pipeline FSM + gates (CD-DEPLOY-RUNBOOK-EXECUTOR W3). Implementations must
// classify the runbook themselves (non-deployment runs are a no-op) — the
// handler forwards EVERY recorded run.
type DeploymentRunSink interface {
	IngestDeploymentRun(ctx context.Context, workspaceID string, rec runbook.RunRecord) error
}

// RunbookHandlers wires the runbook application service to the runbook.* tools.
type RunbookHandlers struct {
	svc             *runbookapp.Service
	bootWorkspaceID string
	deploySink      DeploymentRunSink // optional (W3); nil = no ingestion
}

// NewRunbookHandlers constructs handlers around the application service.
func NewRunbookHandlers(svc *runbookapp.Service) *RunbookHandlers {
	return &RunbookHandlers{svc: svc}
}

// WithBootWorkspaceID sets the boot-time default workspace used when a request
// carries no X-Ukar-Workspace header.
func (h *RunbookHandlers) WithBootWorkspaceID(id string) *RunbookHandlers {
	h.bootWorkspaceID = id
	return h
}

// WithDeploymentRunSink wires the optional W3 pipeline ingestion. Call after
// NewRunbookHandlers; omitting it keeps run-record audit-only.
func (h *RunbookHandlers) WithDeploymentRunSink(s DeploymentRunSink) *RunbookHandlers {
	h.deploySink = s
	return h
}

// Register maps the runbook.* tools onto the mux.
func (h *RunbookHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/runbook.register", h.handleRegister)
	mux.HandleFunc("POST /tools/runbook.list", h.handleList)
	mux.HandleFunc("POST /tools/runbook.show", h.handleShow)
	mux.HandleFunc("POST /tools/runbook.deactivate", h.handleDeactivate)
	mux.HandleFunc("POST /tools/runbook.run-record", h.handleRunRecord)
	mux.HandleFunc("POST /tools/runbook.runs", h.handleRuns)
	mux.HandleFunc("POST /tools/runbook.types", h.handleTypes)
	mux.HandleFunc("POST /tools/runbook.prune", h.handlePrune)
	mux.HandleFunc("POST /tools/runbook.delete", h.handleDelete)
	mux.HandleFunc("POST /tools/runbook.export", h.handleExport)
	mux.HandleFunc("POST /tools/runbook.import", h.handleImport)
}

type exportReq struct {
	WorkspaceID string              `json:"workspace_id"`
	IDs         []string            `json:"ids"`
	Type        runbook.RunbookType `json:"type"`
	Redact      *bool               `json:"redact"` // default true
}

// handleExport serializes runbook definitions (steps+type+chain, no run history) into a
// portable bundle, optionally filtered by ids/type and redacting secret-looking text.
func (h *RunbookHandlers) handleExport(w http.ResponseWriter, r *http.Request) {
	var req exportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	redact := req.Redact == nil || *req.Redact
	bundle, err := h.svc.Export(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.IDs, req.Type, redact)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, bundle)
}

type importReq struct {
	WorkspaceID string                  `json:"workspace_id"`
	Bundle      runbookapp.ExportBundle `json:"bundle"`
}

// handleImport registers every runbook of a bundle into the target workspace
// (idempotent, two-phase chain resolution), returning a per-runbook outcome report.
func (h *RunbookHandlers) handleImport(w http.ResponseWriter, r *http.Request) {
	var req importReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Import(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.Bundle)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *RunbookHandlers) effectiveWS(r *http.Request, bodyWS string) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	if bodyWS != "" {
		return bodyWS
	}
	return h.bootWorkspaceID
}

type registerReq struct {
	ID          string              `json:"id"`
	WorkspaceID string              `json:"workspace_id"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Type        runbook.RunbookType `json:"type"`
	Steps       []runbook.Step      `json:"steps"`
	Chain       []runbook.ChainLink `json:"chain"`
}

func (h *RunbookHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	rb := runbook.Runbook{
		ID:          req.ID,
		WorkspaceID: h.effectiveWS(r, req.WorkspaceID),
		Title:       req.Title,
		Description: req.Description,
		Type:        req.Type,
		Steps:       req.Steps,
		Chain:       req.Chain,
	}
	out, err := h.svc.Register(r.Context(), rb)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, out)
}

type listReq struct {
	WorkspaceID string              `json:"workspace_id"`
	ActiveOnly  *bool               `json:"active_only"`
	Type        runbook.RunbookType `json:"type"`
}

func (h *RunbookHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req listReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	activeOnly := req.ActiveOnly == nil || *req.ActiveOnly
	rbs, err := h.svc.ListByType(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.Type, activeOnly)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"runbooks": rbs, "count": len(rbs)})
}

type idReq struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *RunbookHandlers) handleShow(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	rb, err := h.svc.Show(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.ID)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, rb)
}

func (h *RunbookHandlers) handleDeactivate(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.Deactivate(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.ID); err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "id": req.ID})
}

func (h *RunbookHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.DeleteRunbook(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.ID); err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "id": req.ID, "deleted": true})
}

func (h *RunbookHandlers) handleRunRecord(w http.ResponseWriter, r *http.Request) {
	var rec runbook.RunRecord
	if !httputil.DecodeJSON(w, r, &rec) {
		return
	}
	rec.WorkspaceID = h.effectiveWS(r, rec.WorkspaceID)
	if err := h.svc.RecordRun(r.Context(), rec); err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	resp := map[string]any{"ack": true, "id": rec.ID}
	// W3: feed the deploy pipeline from deployment runs. The audit above is
	// already persisted — an ingestion failure is surfaced in the response,
	// never swallowed and never allowed to lose the audit trail.
	if h.deploySink != nil {
		if err := h.deploySink.IngestDeploymentRun(r.Context(), rec.WorkspaceID, rec); err != nil {
			resp["pipeline_error"] = err.Error()
		}
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
}

type runsReq struct {
	WorkspaceID string `json:"workspace_id"`
	RunbookID   string `json:"runbook_id"`
	Limit       int    `json:"limit"`
}

func (h *RunbookHandlers) handleRuns(w http.ResponseWriter, r *http.Request) {
	var req runsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	runs, err := h.svc.ListRuns(r.Context(), h.effectiveWS(r, req.WorkspaceID), req.RunbookID, req.Limit)
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs, "count": len(runs)})
}

func (h *RunbookHandlers) handleTypes(w http.ResponseWriter, _ *http.Request) {
	types := h.svc.ListTypes()
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"types": types, "count": len(types)})
}

type pruneReq struct {
	WorkspaceID   string              `json:"workspace_id"`
	Type          runbook.RunbookType `json:"type"`
	OlderThanDays int                 `json:"older_than_days"`
	Hard          bool                `json:"hard"`
}

func (h *RunbookHandlers) handlePrune(w http.ResponseWriter, r *http.Request) {
	var req pruneReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	pruned, err := h.svc.PruneRunbooks(r.Context(), h.effectiveWS(r, req.WorkspaceID),
		runbookapp.PruneOpts{Type: req.Type, OlderThanDays: req.OlderThanDays, Hard: req.Hard})
	if err != nil {
		httputil.WriteError(w, runbookErr(err), err.Error())
		return
	}
	mode := "deactivated"
	if req.Hard {
		mode = "deleted"
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"pruned": pruned, "count": len(pruned), "mode": mode})
}

func runbookErr(err error) int {
	switch {
	case errors.Is(err, runbook.ErrRunbookNotFound):
		return http.StatusNotFound
	case errors.Is(err, runbook.ErrInvalidRunbook), errors.Is(err, runbook.ErrInvalidStep),
		errors.Is(err, runbook.ErrUnknownRunbookType), errors.Is(err, runbook.ErrInvalidChain):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
