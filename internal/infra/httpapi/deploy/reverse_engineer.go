package deployhttp

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DeployReverseEngineerSvc reads live deploy config and audits it against the
// env manifests (EP-115 W1). Read-only.
type DeployReverseEngineerSvc interface {
	Audit(ctx context.Context, project, region string, env deploy.Env) (deploy.ReverseEngineerReport, error)
	// AuditOne audits one service by its LOGICAL name; an unknown name is
	// deploy.ErrNotFound and nothing is read (CD-DEPLOY-AUDIT-BRIEF-SHAPE).
	AuditOne(ctx context.Context, project, region string, env deploy.Env, service string) (deploy.ReverseEngineerReport, error)
	// ReconcileToGraph writes the observed live config into the ICG service
	// entities' metadata (EP-115 W1b). Separate from the read-only Audit.
	ReconcileToGraph(ctx context.Context, project, region string, env deploy.Env) (deploy.ReconcileGraphResult, error)
}

type reverseEngineerReq struct {
	Project string `json:"project"`
	Region  string `json:"region"`
	Env     string `json:"env"`
	// Service limits the audit to one service (logical name) and returns its full detail.
	Service string `json:"service,omitempty"`
	// Format is full (default) or brief (see reverse_engineer_brief.go).
	Format string `json:"format,omitempty"`
}

func (h *DeployHandlers) handleReverseEngineer(w http.ResponseWriter, r *http.Request) {
	var req reverseEngineerReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Project == "" || req.Region == "" || req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project, region and env are required")
		return
	}
	brief, ok := reverseBrief(w, r, req.Format)
	if !ok {
		return
	}
	svc := h.reverseEngineer(r)
	if svc == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "reverse-engineer reader not configured")
		return
	}
	var (
		report deploy.ReverseEngineerReport
		err    error
	)
	if req.Service != "" {
		report, err = svc.AuditOne(r.Context(), req.Project, req.Region, deploy.Env(req.Env), req.Service)
	} else {
		report, err = svc.Audit(r.Context(), req.Project, req.Region, deploy.Env(req.Env))
	}
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	if brief {
		httputil.WriteJSON(w, http.StatusOK, toAuditBrief(report))
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

func (h *DeployHandlers) handleReconcileGraph(w http.ResponseWriter, r *http.Request) {
	var req reverseEngineerReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Project == "" || req.Region == "" || req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project, region and env are required")
		return
	}
	brief, ok := reverseBrief(w, r, req.Format)
	if !ok {
		return
	}
	svc := h.reverseEngineer(r)
	if svc == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "reverse-engineer reader not configured")
		return
	}
	result, err := svc.ReconcileToGraph(r.Context(), req.Project, req.Region, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	if brief {
		httputil.WriteJSON(w, http.StatusOK, toReconcileBrief(result))
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
