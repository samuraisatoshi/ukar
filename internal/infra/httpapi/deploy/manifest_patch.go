package deployhttp

import (
	"encoding/json"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// manifestPatchReq is the unified request for deploy.manifest-patch.
type manifestPatchReq struct {
	Service string          `json:"service"`
	Env     string          `json:"env"`
	Op      string          `json:"op"`
	Value   json.RawMessage `json:"value"`
	// DryRun is read by the account ops only (set-sa, remove-sa): it shows the
	// change and writes nothing.
	DryRun bool `json:"dry_run"`
}

// deprecatedManifestDTO embeds manifestDTO and adds a deprecation notice so
// callers know which shallow tool was called and what to use instead.
type deprecatedManifestDTO struct {
	manifestDTO
	Deprecated map[string]string `json:"_deprecated,omitempty"`
}

// handleManifestPatch is the deep-module replacement for the 5 shallow
// add-* tools and the 2 remove-* tools.
// Ops: add-env-var | add-flag | add-iam | add-sa | add-service |
//
//	remove-env-var | remove-flag | set-sa | remove-sa
func (h *DeployHandlers) handleManifestPatch(w http.ResponseWriter, r *http.Request) {
	var req manifestPatchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Op == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and op are required")
		return
	}
	ctx := r.Context()
	env := deploy.Env(req.Env)

	var (
		m   deploy.Manifest
		err error
	)

	switch req.Op {
	case "add-env-var":
		var v struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Secret bool   `json:"secret"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Key == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.key required for add-env-var")
			return
		}
		m, err = h.manifest(r).AddEnvVar(ctx, req.Service, env, deploy.EnvVar{Key: v.Key, Value: v.Value, Secret: v.Secret})

	case "add-flag":
		var v struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Name == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.name required for add-flag")
			return
		}
		m, err = h.manifest(r).AddFlag(ctx, req.Service, env, deploy.Flag{Name: v.Name, Enabled: v.Enabled})

	case "add-iam":
		var v struct {
			Member string `json:"member"`
			Role   string `json:"role"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Member == "" || v.Role == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.member and value.role required for add-iam")
			return
		}
		m, err = h.manifest(r).AddIAM(ctx, req.Service, env, deploy.IAMBinding{Member: v.Member, Role: v.Role})

	case "add-sa":
		var v struct {
			ServiceAccount string `json:"service_account"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.ServiceAccount == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.service_account required for add-sa")
			return
		}
		m, err = h.manifest(r).AddServiceAccount(ctx, req.Service, env, v.ServiceAccount)

	case "add-service":
		var v struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Name == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.name required for add-service")
			return
		}
		m, err = h.manifest(r).AddService(ctx, req.Service, env, deploy.ServiceSpec{Name: v.Name, Version: v.Version})

	case "remove-env-var":
		var v struct {
			Key string `json:"key"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Key == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.key required for remove-env-var")
			return
		}
		m, err = h.manifest(r).RemoveEnvVar(ctx, req.Service, env, v.Key)

	case "remove-flag":
		var v struct {
			Name string `json:"name"`
		}
		if !patchDecodeValue(w, req.Value, &v) {
			return
		}
		if v.Name == "" {
			httputil.WriteError(w, http.StatusBadRequest, "value.name required for remove-flag")
			return
		}
		m, err = h.manifest(r).RemoveFlag(ctx, req.Service, env, v.Name)

	case "set-sa", "remove-sa":
		// CD-DEPLOY-MANIFEST-SET-SA: the account ops answer with the change and
		// write an audit entry, so they have their own handler.
		h.patchServiceAccount(w, r, req)
		return

	default:
		httputil.WriteError(w, http.StatusBadRequest,
			"unknown op: "+req.Op+"; supported: add-env-var|add-flag|add-iam|add-sa|add-service|remove-env-var|remove-flag|set-sa|remove-sa")
		return
	}

	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

// patchDecodeValue decodes raw JSON into v and writes a 400 on failure.
func patchDecodeValue(w http.ResponseWriter, raw json.RawMessage, v any) bool {
	if len(raw) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "value is required")
		return false
	}
	if err := json.Unmarshal(raw, v); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid value: "+err.Error())
		return false
	}
	return true
}
