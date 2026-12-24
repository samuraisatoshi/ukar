package deployhttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// manifestSubscriptionReq is the request DTO shared by add/remove subscription —
// split out of manifest.go (CD-DEPLOY-MANIFEST-REMOVE-SUBSCRIPTION) to keep that
// file under the 550-LOC guardrail.
type manifestSubscriptionReq struct {
	Service      string `json:"service"`
	Env          string `json:"env"`
	Subscription string `json:"subscription"`
	DryRun       bool   `json:"dry_run"`
}

func (h *DeployHandlers) handleManifestAddSubscription(w http.ResponseWriter, r *http.Request) {
	var req manifestSubscriptionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Subscription == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and subscription are required")
		return
	}
	if c := h.iacConfig(r); c != nil {
		ok, err := c.HasEntry(r.Context(), req.Subscription, req.Env)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "registry check failed: "+err.Error())
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusUnprocessableEntity,
				"subscription "+req.Subscription+" has no governance record. First run iac_config-manage action=upsert with description, owner and justification")
			return
		}
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	m, err := h.manifest(r).AddSubscription(r.Context(), req.Service, deploy.Env(req.Env), req.Subscription)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestRemoveSubscription(w http.ResponseWriter, r *http.Request) {
	var req manifestSubscriptionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Subscription == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and subscription are required")
		return
	}
	m, err := h.manifest(r).RemoveSubscription(r.Context(), req.Service, deploy.Env(req.Env), req.Subscription)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}
