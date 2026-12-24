package icghttp

import (
	"encoding/json"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.policy-add ──────────────────────────────────────────────────────────
// Policies are a global catalog, not workspace-scoped (see icg.Store).

type policyAddReq struct {
	ID          string          `json:"id"`
	Domain      string          `json:"domain"`
	Severity    string          `json:"severity"`
	Rule        json.RawMessage `json:"rule"`
	Description string          `json:"description"`
}

func (h *ICGHandlers) handlePolicyAdd(w http.ResponseWriter, r *http.Request) {
	var req policyAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Domain == "" || req.Severity == "" || len(req.Rule) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "id, domain, severity, rule are required")
		return
	}
	p := icg.Policy{
		ID:          req.ID,
		Domain:      icg.PolicyDomain(req.Domain),
		Severity:    icg.PolicySeverity(req.Severity),
		Rule:        req.Rule,
		Description: req.Description,
		Active:      true,
	}
	if err := h.svc.AddPolicy(r.Context(), p); err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	resp := map[string]any{"ack": true, "id": req.ID}
	// The add is never refused for a rule that cannot be evaluated; the caller gets warnings (CD-ICG-POLICY-FAIL-CLOSED).
	if warnings := icgapp.RuleIntegrity(p); len(warnings) > 0 {
		resp["warnings"] = warnings
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
}

// ─── icg.policy-list ─────────────────────────────────────────────────────────

type policyListReq struct {
	Domain     string `json:"domain"`
	Severity   string `json:"severity"`
	ActiveOnly *bool  `json:"active_only"`
}

func (h *ICGHandlers) handlePolicyList(w http.ResponseWriter, r *http.Request) {
	var req policyListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	activeOnly := req.ActiveOnly == nil || *req.ActiveOnly
	policies, err := h.svc.ListPolicies(r.Context(),
		icg.PolicyDomain(req.Domain),
		icg.PolicySeverity(req.Severity),
		activeOnly,
	)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"policies": policies, "count": len(policies)})
}

// ─── icg.policy-deactivate ───────────────────────────────────────────────────

type policyDeactivateReq struct {
	ID string `json:"id"`
}

func (h *ICGHandlers) handlePolicyDeactivate(w http.ResponseWriter, r *http.Request) {
	var req policyDeactivateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.svc.DeactivatePolicy(r.Context(), req.ID); err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "id": req.ID, "active": false})
}

// ─── icg.compliance-eval ─────────────────────────────────────────────────────

type complianceEvalReq struct {
	Env         string `json:"env"`
	EntityID    string `json:"entity_id"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleComplianceEval(w http.ResponseWriter, r *http.Request) {
	var req complianceEvalReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	report, err := h.svc.ComplianceEval(r.Context(), h.resolveWS(r, req.WorkspaceID), h.sessionID(r), req.Env, req.EntityID)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

// ─── icg.compliance-report ───────────────────────────────────────────────────

type complianceReportReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleComplianceReport(w http.ResponseWriter, r *http.Request) {
	var req complianceReportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	report, err := h.svc.ComplianceReport(r.Context(), h.resolveWS(r, req.WorkspaceID), h.sessionID(r), req.Env)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

// ─── icg.diff ────────────────────────────────────────────────────────────────

type graphDiffReq struct {
	EnvA        string `json:"env_a"`
	EnvB        string `json:"env_b"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleGraphDiff(w http.ResponseWriter, r *http.Request) {
	var req graphDiffReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.EnvA == "" || req.EnvB == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env_a and env_b are required")
		return
	}
	result, err := h.svc.GraphDiff(r.Context(), h.resolveWS(r, req.WorkspaceID), req.EnvA, req.EnvB)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
