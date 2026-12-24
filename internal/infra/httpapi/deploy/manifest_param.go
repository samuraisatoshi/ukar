package deployhttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// manifestParamReq is the request DTO shared by add/remove param — split out of
// manifest.go (CD-DEPLOY-MANIFEST-PARAM-REF) to keep that file under the
// 550-LOC guardrail, mirroring manifest_subscription.go.
type manifestParamReq struct {
	Service   string `json:"service"`
	Env       string `json:"env"`
	Key       string `json:"key"`       // for Remove
	Reference string `json:"reference"` // for Add
	DryRun    bool   `json:"dry_run"`
}

func (h *DeployHandlers) handleManifestAddParam(w http.ResponseWriter, r *http.Request) {
	var req manifestParamReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Key == "" || req.Reference == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service, key, and reference are required")
		return
	}
	if c := h.iacConfig(r); c != nil {
		ok, err := c.HasEntry(r.Context(), req.Key, req.Env)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "registry check failed: "+err.Error())
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusUnprocessableEntity,
				"param "+req.Key+" has no governance record. First run iac_config-manage action=upsert with description, owner and justification")
			return
		}
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	m, err := h.manifest(r).AddParam(r.Context(), req.Service, deploy.Env(req.Env),
		deploy.ParamRef{Key: req.Key, Reference: req.Reference})
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestRemoveParam(w http.ResponseWriter, r *http.Request) {
	var req manifestParamReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and key are required")
		return
	}
	m, err := h.manifest(r).RemoveParam(r.Context(), req.Service, deploy.Env(req.Env), req.Key)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}
