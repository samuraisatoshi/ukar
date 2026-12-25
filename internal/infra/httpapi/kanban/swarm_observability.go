package kbhttp

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"
	"slices"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/opencodeserve"
)

// activeRunLister is the subset of *opencodeserve.Supervisor's API these
// handlers need — an interface (not the concrete type) so tests can inject a
// fake instead of spawning real opencode serve processes.
type activeRunLister interface {
	ActiveRuns() []opencodeserve.ActiveRun
}

// SwarmObservabilityHandlers exposes cross-session observability + forced
// teardown over swarm runs' shared opencode serve processes
// (CD-SWARM-RUN-OBSERVABILITY): any session can see what's active and force
// a stuck run down, not only the orchestrator that started it — mirrors
// agent.instances-list/agent.instances-kill (CD-A2A-PROCESS-SUPERVISOR).
//
// handleRunStatus is unauthenticated (read-only observability, same posture
// as agent.roster/swarm.status). handleRunTeardown is destructive and
// requires the same registration_token as agent.instances-kill (SEC-019
// pattern) — fail-closed at 503 when UKAR_AGENT_TOKEN is not configured.
type SwarmObservabilityHandlers struct {
	runs     activeRunLister
	router   *swarmapp.RuntimeRouter
	proj     *swarmapp.SwarmProjection
	notifier swarmapp.RunCompletionNotifier

	expectedTokenHash [32]byte
	tokenConfigured   bool
}

// NewSwarmObservabilityHandlers constructs SwarmObservabilityHandlers.
func NewSwarmObservabilityHandlers(runs activeRunLister, proj *swarmapp.SwarmProjection, notifier swarmapp.RunCompletionNotifier) *SwarmObservabilityHandlers {
	h := &SwarmObservabilityHandlers{runs: runs, proj: proj, notifier: notifier}
	if raw := os.Getenv("UKAR_AGENT_TOKEN"); raw != "" {
		h.expectedTokenHash = sha256.Sum256([]byte(raw))
		h.tokenConfigured = true
	}
	return h
}

// WithRouter includes run-to-runtime metadata from RuntimeRouter in swarm.run-status (ADR-016).
func (h *SwarmObservabilityHandlers) WithRouter(r *swarmapp.RuntimeRouter) *SwarmObservabilityHandlers {
	h.router = r
	return h
}

// Register attaches the two endpoints to mux.
func (h *SwarmObservabilityHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/swarm.run-status", h.handleRunStatus)
	mux.HandleFunc("POST /tools/swarm.run-teardown", h.handleRunTeardown)
}

type runStatusView struct {
	RunID           string   `json:"runId"`
	Port            int      `json:"port,omitempty"`
	Runtimes        []string `json:"runtimes,omitempty"`
	Workers         int      `json:"workers"`
	TerminalWorkers int      `json:"terminalWorkers"`
	Sealed          bool     `json:"sealed"`
}

// handleRunStatus joins the live process list (Supervisor.ActiveRuns) with
// the worker-grouping projection (SwarmProjection.RunSummaries) by runID —
// a UNION, not an intersection: a run can transiently appear in only one of
// the two (e.g. its server just started but no worker-started event landed
// in the projection yet), and that partial state is still worth surfacing
// rather than hiding.
// GET /tools/swarm.run-status
func (h *SwarmObservabilityHandlers) handleRunStatus(w http.ResponseWriter, r *http.Request) {
	byRun := make(map[string]*runStatusView)

	for _, run := range h.runs.ActiveRuns() {
		byRun[run.RunID] = &runStatusView{RunID: run.RunID, Port: run.Port}
	}
	if h.router != nil {
		for runID, kinds := range h.router.ActiveRuntimes() {
			v, ok := byRun[runID]
			if !ok {
				v = &runStatusView{RunID: runID}
				byRun[runID] = v
			}
			for _, k := range kinds {
				v.Runtimes = append(v.Runtimes, string(k))
			}
			slices.Sort(v.Runtimes)
		}
	}
	for _, s := range h.proj.RunSummaries() {
		v, ok := byRun[s.RunID]
		if !ok {
			v = &runStatusView{RunID: s.RunID}
			byRun[s.RunID] = v
		}
		v.Workers = s.Workers
		v.TerminalWorkers = s.Terminal
		v.Sealed = s.Sealed
	}

	views := make([]runStatusView, 0, len(byRun))
	for _, v := range byRun {
		views = append(views, *v)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"runs": views, "count": len(views)})
}

type runTeardownReq struct {
	RunID             string `json:"runId"`
	RegistrationToken string `json:"registrationToken"`
}

// handleRunTeardown force-stops runId's opencode serve process even though
// it was never detected as naturally complete (e.g. the residual leak
// documented in CD-SWARM-OPENCODE-WIRING: a run's only worker had its
// Provision fail right after EnsureServer succeeded, so it never sealed).
// Reuses the same RunCompletionNotifier the automatic completion path uses
// (StopServer + best-effort persisted-record delete), then additionally
// tombstones the projection's run-grouping via MarkRunTornDown — NOT
// ForgetRun. ForgetRun clears workerRun membership outright, which is only
// safe when every known worker is already terminal (the automatic path's
// only entry point). A forced teardown has no such guarantee — it can
// target a run with a still-active worker — so clearing membership here
// would let that worker's eventual real completion event resurrect the run
// (Apply re-adds a workerRun entry on any successful transition), now
// permanently unsealed and never notified again. MarkRunTornDown leaves
// membership alone and marks sealed+notified instead, so the run stays
// listed (with accurate, still-updating counts) but can never be
// mistaken for pending/undetected again.
// POST /tools/swarm.run-teardown  body: {"runId":"<run>","registrationToken":"<token>"}
func (h *SwarmObservabilityHandlers) handleRunTeardown(w http.ResponseWriter, r *http.Request) {
	var req runTeardownReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.RunID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "runId is required")
		return
	}

	// SEC-019 pattern (mirrors agent.instances-kill): fail-closed when no
	// token was configured at boot; constant-time comparison against the
	// hash computed at construction. This is a destructive, cross-session
	// primitive — it must not be reachable by any local caller with no
	// shared secret.
	if !h.tokenConfigured {
		httputil.WriteError(w, http.StatusServiceUnavailable, "agent auth not configured")
		return
	}
	actual := sha256.Sum256([]byte(req.RegistrationToken))
	if subtle.ConstantTimeCompare(h.expectedTokenHash[:], actual[:]) != 1 {
		httputil.WriteError(w, http.StatusUnauthorized, "invalid registration token")
		return
	}

	if err := h.notifier.NotifyRunCompleted(r.Context(), req.RunID); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.proj.MarkRunTornDown(req.RunID)
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "torn down"})
}
