package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ---------------------------------------------------------------------------
// deploy.manifest-group-list — list Services from a manifest
// ---------------------------------------------------------------------------

type manifestGroupListReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
}

type manifestGroupListResp struct {
	Groups []serviceSpecDTO `json:"groups"`
}

func (h *DeployHandlers) handleManifestGroupList(w http.ResponseWriter, r *http.Request) {
	var req manifestGroupListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	m, err := h.manifest(r).Get(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	dtos := make([]serviceSpecDTO, len(m.Services))
	for i, s := range m.Services {
		dtos[i] = serviceSpecDTO{Name: s.Name, Version: s.Version}
	}
	httputil.WriteJSON(w, http.StatusOK, manifestGroupListResp{Groups: dtos})
}

// ---------------------------------------------------------------------------
// deploy.manifest-group-show — get a single ServiceSpec by name
// ---------------------------------------------------------------------------

type manifestGroupShowReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Name    string `json:"name"`
}

func (h *DeployHandlers) handleManifestGroupShow(w http.ResponseWriter, r *http.Request) {
	var req manifestGroupShowReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and name are required")
		return
	}
	svc, err := h.manifest(r).GroupShow(r.Context(), req.Service, deploy.Env(req.Env), req.Name)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, serviceSpecDTO{Name: svc.Name, Version: svc.Version})
}

// ---------------------------------------------------------------------------
// deploy.manifest-sync — validate manifest; return {synced, problems:[]}
// ---------------------------------------------------------------------------

type manifestSyncReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
}

type manifestSyncResp struct {
	Synced   bool     `json:"synced"`
	Problems []string `json:"problems"`
}

func (h *DeployHandlers) handleManifestSync(w http.ResponseWriter, r *http.Request) {
	var req manifestSyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	problems, err := h.manifest(r).Validate(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	if problems == nil {
		problems = []string{}
	}
	httputil.WriteJSON(w, http.StatusOK, manifestSyncResp{Synced: len(problems) == 0, Problems: problems})
}

// ---------------------------------------------------------------------------
// deploy.manifest-target-set — copy manifest to a target environment
// ---------------------------------------------------------------------------

type manifestTargetSetReq struct {
	Service   string `json:"service"`
	Env       string `json:"env"`
	TargetEnv string `json:"target_env"`
}

type manifestTargetSetResp struct {
	Set       bool   `json:"set"`
	TargetEnv string `json:"target_env"`
}

func (h *DeployHandlers) handleManifestTargetSet(w http.ResponseWriter, r *http.Request) {
	var req manifestTargetSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.TargetEnv == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and target_env are required")
		return
	}
	// W4 (CD-DEPLOY-ENV-LADDER): promotion only advances to the NEXT env of
	// the workspace's active corridor — never skips, never goes sideways.
	lad, err := h.activeLadder(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "promotion ladder: "+err.Error())
		return
	}
	next, err := lad.Next(deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if deploy.Env(req.TargetEnv) != next {
		httputil.WriteError(w, http.StatusUnprocessableEntity,
			"promotion outside the ladder: "+req.Env+"→"+req.TargetEnv+" (the active ladder "+lad.String()+" requires the next env "+string(next)+")")
		return
	}
	if _, err := h.manifest(r).CopyToEnv(r.Context(), req.Service, deploy.Env(req.Env), deploy.Env(req.TargetEnv)); err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, manifestTargetSetResp{Set: true, TargetEnv: req.TargetEnv})
}

// ---------------------------------------------------------------------------
// deploy.infra-verify — validate + audit; return {ok, checks:[]}
// ---------------------------------------------------------------------------

type infraVerifyReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
}

type infraVerifyCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "ok" | "fail"
	Detail string `json:"detail,omitempty"`
}

type infraVerifyResp struct {
	OK     bool               `json:"ok"`
	Checks []infraVerifyCheck `json:"checks"`
}

func (h *DeployHandlers) handleInfraVerify(w http.ResponseWriter, r *http.Request) {
	var req infraVerifyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	vProblems, aFindings, err := h.manifest(r).InfraVerify(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	checks := make([]infraVerifyCheck, 0, 2)
	allOK := true
	if len(vProblems) > 0 {
		checks = append(checks, infraVerifyCheck{Name: "manifest-validate", Status: "fail", Detail: strings.Join(vProblems, "; ")})
		allOK = false
	} else {
		checks = append(checks, infraVerifyCheck{Name: "manifest-validate", Status: "ok"})
	}
	if len(aFindings) > 0 {
		checks = append(checks, infraVerifyCheck{Name: "manifest-audit", Status: "fail", Detail: strings.Join(aFindings, "; ")})
		allOK = false
	} else {
		checks = append(checks, infraVerifyCheck{Name: "manifest-audit", Status: "ok"})
	}
	httputil.WriteJSON(w, http.StatusOK, infraVerifyResp{OK: allOK, Checks: checks})
}
