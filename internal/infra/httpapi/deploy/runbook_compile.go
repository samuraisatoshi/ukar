package deployhttp

import (
	"context"
	"net/http"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// runbook_compile.go — CD-DEPLOY-RUNBOOK-COMPILER W1-05.
// POST /tools/deploy.runbook-compile — compiles (service, env) into a
// deployment runbook. dry_run=true renders without persisting. Scoped to the
// request's governance workspace like every manifest read.

// DeployRunbookCompileSvc is the per-request compile surface built by the
// composition root (resolves runtime_prefix/overrides + cloud projects from
// the scope workspace at call time).
type DeployRunbookCompileSvc interface {
	Compile(ctx context.Context, service string, env deploy.Env, dryRun bool) (depapp.CompileResult, error)
}

type runbookCompileReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

type runbookCompileStepDTO struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	TimeoutSec  int    `json:"timeout_sec"`
	Confirm     bool   `json:"confirm,omitempty"`
}

type runbookCompilePhaseDTO struct {
	Name  string                  `json:"name"`
	Steps []runbookCompileStepDTO `json:"steps"`
}

type runbookCompileResp struct {
	RunbookID   string                   `json:"runbook_id"`
	RuntimeName string                   `json:"runtime_name"`
	Version     int                      `json:"version"`
	Registered  bool                     `json:"registered"`
	DryRun      bool                     `json:"dry_run"`
	Phases      []runbookCompilePhaseDTO `json:"phases"`
}

func (h *DeployHandlers) handleRunbookCompile(w http.ResponseWriter, r *http.Request) {
	var req runbookCompileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and env are required")
		return
	}
	svc := h.runbookCompile(r)
	if svc == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "runbook compiler not configured")
		return
	}
	res, err := svc.Compile(r.Context(), req.Service, deploy.Env(req.Env), req.DryRun)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toRunbookCompileResp(res))
}

func toRunbookCompileResp(res depapp.CompileResult) runbookCompileResp {
	phases := make([]runbookCompilePhaseDTO, len(res.Runbook.Phases))
	for i, p := range res.Runbook.Phases {
		steps := make([]runbookCompileStepDTO, len(p.Steps))
		for j, s := range p.Steps {
			steps[j] = runbookCompileStepDTO{Command: s.Command, Description: s.Description, TimeoutSec: s.TimeoutSec, Confirm: s.Confirm}
		}
		phases[i] = runbookCompilePhaseDTO{Name: string(p.Name), Steps: steps}
	}
	return runbookCompileResp{
		RunbookID:   res.RunbookID,
		RuntimeName: res.RuntimeName,
		Version:     res.Version,
		Registered:  res.Registered,
		DryRun:      res.DryRun,
		Phases:      phases,
	}
}
