package kbhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SwarmJSONHandlers exposes four JSON control endpoints for swarm workers:
// start, complete, fail, and status. Bearer-token auth is enforced at the
// server level by RequireToken (app.NewServer); the token parameter is
// accepted for constructor-signature symmetry with other handler types.
type SwarmJSONHandlers struct {
	svc      *swarmapp.SwarmService
	proj     *swarmapp.SwarmProjection
	finisher *swarmapp.RunFinisher
}

// NewSwarmJSONHandlers wires the handlers to their service and projection.
func NewSwarmJSONHandlers(svc *swarmapp.SwarmService, proj *swarmapp.SwarmProjection, _ string) *SwarmJSONHandlers {
	return &SwarmJSONHandlers{svc: svc, proj: proj}
}

// WithRunFinisher makes swarm.run-seal finish the run when its last worker
// already ended. Without it, sealing only marks the run (the worker-event path
// still finishes runs that are sealed first).
func (h *SwarmJSONHandlers) WithRunFinisher(f *swarmapp.RunFinisher) *SwarmJSONHandlers {
	h.finisher = f
	return h
}

// Register mounts the JSON routes on mux.
func (h *SwarmJSONHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/swarm.start", h.handleStart)
	mux.HandleFunc("POST /tools/swarm.complete", h.handleComplete)
	mux.HandleFunc("POST /tools/swarm.fail", h.handleFail)
	mux.HandleFunc("GET /tools/swarm.status", h.handleStatus)
	mux.HandleFunc("POST /tools/swarm.run-seal", h.handleRunSeal)
}

// handleStart provisions a worktree for a new worker; with a prompt it also opens its session.
// POST /tools/swarm.start  body: {"workerId","branch","runId","prompt"?,"model"?: "providerID/modelID"}
func (h *SwarmJSONHandlers) handleStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string `json:"workerId"`
		Branch   string `json:"branch"`
		RunID    string `json:"runId"`
		Prompt   string `json:"prompt"`
		Model    string `json:"model"`
		Runtime  string `json:"runtime"`
		Pool     string `json:"pool"`
		Sandbox  string `json:"sandbox"`
		MaxTurns int    `json:"maxTurns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, err := swarm.NewWorkerID(req.WorkerID); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "workerId is required")
		return
	}
	if req.Branch == "" {
		httputil.WriteError(w, http.StatusBadRequest, "branch is required")
		return
	}
	if req.RunID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "runId is required")
		return
	}
	opts, err := startOptions(req.Prompt, req.Model, req.Runtime, req.Pool, req.Sandbox, req.MaxTurns)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.StartWorkerWith(r.Context(), req.WorkerID, req.Branch, req.RunID, opts); err != nil {
		httputil.WriteError(w, swarmErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

// startOptions builds the session options of a start. model is "providerID/modelID"
// and needs a prompt; no prompt and no model give the old start.
func startOptions(prompt, model, runtime, pool, sandbox string, maxTurns int) (swarmapp.StartOptions, error) {
	rt, err := swarm.NormalizeRuntimeKind(runtime)
	if err != nil {
		return swarmapp.StartOptions{}, err
	}
	pk := swarm.PoolKind(strings.ToLower(strings.TrimSpace(pool)))
	if pk != "" && !pk.Valid() {
		return swarmapp.StartOptions{}, fmt.Errorf("pool %q is invalid: want cloud or local", pool)
	}
	opts := swarmapp.StartOptions{
		Prompt:   prompt,
		Runtime:  rt,
		Pool:     pk,
		Sandbox:  strings.TrimSpace(sandbox),
		MaxTurns: maxTurns,
	}
	if model == "" {
		return opts, nil
	}
	if prompt == "" {
		return opts, errors.New("model needs a prompt: a start without prompt opens no session")
	}
	provider, id, ok := strings.Cut(model, "/")
	if !ok || provider == "" || id == "" || strings.ContainsAny(model, " \t\n") {
		return opts, fmt.Errorf("model %q is malformed: want providerID/modelID, for example ukar-no-route/none", model)
	}
	opts.ProviderID, opts.ModelID = provider, id
	return opts, nil
}

// handleComplete releases a worker's worktree and marks it done.
// POST /tools/swarm.complete  body: {"workerId":"<id>","runId":"<run>","cardRef":"<optional>"}
func (h *SwarmJSONHandlers) handleComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string `json:"workerId"`
		RunID    string `json:"runId"`
		CardRef  string `json:"cardRef"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, err := swarm.NewWorkerID(req.WorkerID); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "workerId is required")
		return
	}
	if req.RunID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "runId is required")
		return
	}
	if err := h.svc.CompleteWorker(r.Context(), req.WorkerID, req.RunID, swarm.NewCardRef(req.CardRef)); err != nil {
		httputil.WriteError(w, swarmErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}

// handleFail releases a worker's worktree and marks it failed.
// POST /tools/swarm.fail  body: {"workerId":"<id>","runId":"<run>","reason":"<optional>"}
func (h *SwarmJSONHandlers) handleFail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string `json:"workerId"`
		RunID    string `json:"runId"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, err := swarm.NewWorkerID(req.WorkerID); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "workerId is required")
		return
	}
	if req.RunID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "runId is required")
		return
	}
	if err := h.svc.FailWorker(r.Context(), req.WorkerID, req.RunID, req.Reason); err != nil {
		httputil.WriteError(w, swarmErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "failed"})
}

// handleRunSeal declares that runId's worker roster is final — no more
// swarm.start calls will be issued for this run. Required before
// TryMarkRunCompleted can ever fire for a run (CD-SWARM-RUN-AGGREGATE):
// without an explicit seal, a run whose workers are started one at a time
// would appear complete the instant its first worker finishes, before later
// workers have even started. Idempotent — sealing an already-sealed or
// unknown runId is not an error.
// POST /tools/swarm.run-seal  body: {"runId":"<run>"}
func (h *SwarmJSONHandlers) handleRunSeal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunID string `json:"runId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.RunID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "runId is required")
		return
	}
	if h.finisher == nil {
		h.proj.MarkRunSealed(req.RunID)
	} else if _, err := h.finisher.Seal(r.Context(), req.RunID); err != nil {
		// The seal itself worked; only the teardown of the run server failed.
		slog.Error("swarm: run completion notify failed", "runID", req.RunID, "err", err)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "sealed"})
}

// swarmErrStatus maps swarm domain sentinels to HTTP status codes.
// not-found → 404; already-exists/conflict/busy → 409; everything else → 500.
func swarmErrStatus(err error) int {
	switch {
	case errors.Is(err, swarm.ErrUnsupportedRuntime):
		return http.StatusBadRequest
	case errors.Is(err, swarm.ErrWorkerNotFound):
		return http.StatusNotFound
	case errors.Is(err, swarm.ErrWorkerAlreadyExists), errors.Is(err, swarmapp.ErrWorkerBusy):
		return http.StatusConflict
	case errors.Is(err, swarm.ErrLocalPoolFull):
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

// handleStatus returns the full snapshot or a single worker's current status.
// GET /tools/swarm.status               → full snapshot (workerID → status map)
// GET /tools/swarm.status?worker_id=<x> → {"status":"<status>","sessionId":"<id>"}
// The MCP tool sends workerId, so both names are read. sessionId is present
// only when the worker has a session (CD-SWARM-WORKER-SESSION-WIRING).
func (h *SwarmJSONHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	workerIDParam := r.URL.Query().Get("worker_id")
	if workerIDParam == "" {
		workerIDParam = r.URL.Query().Get("workerId")
	}
	if workerIDParam == "" {
		httputil.WriteJSON(w, http.StatusOK, h.proj.Snapshot())
		return
	}
	if _, err := swarm.NewWorkerID(workerIDParam); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "worker_id is invalid")
		return
	}
	snap := h.proj.Snapshot()
	status, ok := snap[workerIDParam]
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "worker not found")
		return
	}
	out := map[string]string{"status": string(status)}
	if sessionID, ok := h.svc.WorkerSession(workerIDParam); ok {
		out["sessionId"] = sessionID
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}
