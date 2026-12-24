// Package kbhttp — swarm.teammate-register + swarm.reap-teammates
// (CD-SWARM-TEAMMATE-REAP): the OS-process/tmux counterpart to
// environment.registry-* (EP-121 W7, worktree) and
// swarm.run-status/-teardown (CD-SWARM-RUN-OBSERVABILITY, opencode-serve).
//
// Neither of those two registries tracks the tmux session + named-teammate
// `claude` CLI processes the /swarm-start skill spawns via TeamCreate (Agent
// Teams mode) — Claude Code exposes no listing API for them (unlike
// `claude agents --json` for --background sessions), so without an explicit
// register call there is no way for UKAR to ever discover or reap an abandoned
// one. Real-world finding (2026-08-11): a 17-day-old swarm, 6 claude
// processes, ~60 descendant MCP/lsp/snyk processes, found only via manual
// `ps`/`btop` inspection.
package kbhttp

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// SwarmTeammateHandlers exposes swarm.teammate-register (unauthenticated —
// same posture as environment.registry-claim, a provision-time bookkeeping
// call) and swarm.reap-teammates (destructive — same SEC-019 fail-closed
// token gate as swarm.run-teardown/agent.instances-kill).
type SwarmTeammateHandlers struct {
	reg    *envregistry.Registry
	reaper *swarmapp.TeammateReapService
	bootWS string

	expectedTokenHash [32]byte
	tokenConfigured   bool
}

// NewSwarmTeammateHandlers constructs SwarmTeammateHandlers.
func NewSwarmTeammateHandlers(reg *envregistry.Registry, reaper *swarmapp.TeammateReapService, bootWS string) *SwarmTeammateHandlers {
	h := &SwarmTeammateHandlers{reg: reg, reaper: reaper, bootWS: bootWS}
	if raw := os.Getenv("UKAR_AGENT_TOKEN"); raw != "" {
		h.expectedTokenHash = sha256.Sum256([]byte(raw))
		h.tokenConfigured = true
	}
	return h
}

// Register attaches the two endpoints to mux.
func (h *SwarmTeammateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/swarm.teammate-register", h.handleRegister)
	mux.HandleFunc("POST /tools/swarm.reap-teammates", h.handleReap)
}

func (h *SwarmTeammateHandlers) effectiveWS(r *http.Request, bodyWS string) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	if bodyWS != "" {
		return bodyWS
	}
	return h.bootWS
}

type teammateRegisterReq struct {
	TmuxSession string `json:"tmux_session"`
	PIDs        []int  `json:"pids"`
	Owner       string `json:"owner"`
	CardID      string `json:"card_id"`
	RunID       string `json:"run_id"`
	Purpose     string `json:"purpose"`
	WorkspaceID string `json:"workspace_id"`
}

// handleRegister records one swarm-teammate fleet — called by the /swarm-start
// skill right after each TeamCreate, so the fleet becomes discoverable and
// reapable even if the orchestrator that spawned it is later gone. Bookkeeping
// only, no process is touched — mirrors environment.registry-claim's posture.
func (h *SwarmTeammateHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req teammateRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.TmuxSession) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "tmux_session is required")
		return
	}
	if len(req.PIDs) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "pids is required (at least one top-level teammate PID)")
		return
	}
	pidStrs := make([]string, len(req.PIDs))
	for i, pid := range req.PIDs {
		pidStrs[i] = strconv.Itoa(pid)
	}
	h.reg.Record(envregistry.EnvRecord{
		EnvID:       req.TmuxSession,
		WorkspaceID: h.effectiveWS(r, req.WorkspaceID),
		Kind:        envregistry.KindSwarmTeammate,
		Path:        strings.Join(pidStrs, ","),
		Owner:       req.Owner,
		OwnerKind:   "swarm",
		Purpose:     req.Purpose,
		CardID:      req.CardID,
		TaskID:      req.RunID,
	})
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"registered": req.TmuxSession})
}

type reapTeammatesReq struct {
	OlderThanMinutes  int    `json:"older_than_minutes"`
	RegistrationToken string `json:"registration_token"`
}

// handleReap force-kills every registered teammate fleet older than the
// requested threshold: tmux kill-server on the session, then a direct SIGKILL
// per registered PID as a fallback (tmux kill-server alone was observed NOT
// to always reap Claude Code's own processes — see TeammateKiller). Requires
// the same registration_token as swarm.run-teardown/agent.instances-kill.
func (h *SwarmTeammateHandlers) handleReap(w http.ResponseWriter, r *http.Request) {
	var req reapTeammatesReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// SEC-019 pattern (mirrors swarm.run-teardown/agent.instances-kill):
	// fail-closed when no token was configured at boot; constant-time
	// comparison against the hash computed at construction.
	if !h.tokenConfigured {
		httputil.WriteError(w, http.StatusServiceUnavailable, "agent auth not configured")
		return
	}
	actual := sha256.Sum256([]byte(req.RegistrationToken))
	if subtle.ConstantTimeCompare(h.expectedTokenHash[:], actual[:]) != 1 {
		httputil.WriteError(w, http.StatusUnauthorized, "invalid registration token")
		return
	}

	olderThan := time.Duration(req.OlderThanMinutes) * time.Minute
	reaped, err := h.reaper.Reap(r.Context(), olderThan)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"reaped": reaped})
}
