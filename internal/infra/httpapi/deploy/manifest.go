package deployhttp

import (
	"fmt"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// registerManifestRoutes attaches every deploy.manifest-* tool endpoint to mux.
// Split out of deploy.go's Register (LOC guardrail — deploy.go registers every
// deploy sub-resource, not just the manifest surface).
func (h *DeployHandlers) registerManifestRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/deploy.manifest-save", h.handleManifestSave)
	mux.HandleFunc("POST /tools/deploy.manifest-get", h.handleManifestGet)
	mux.HandleFunc("POST /tools/deploy.manifest-list", h.handleManifestList)
	// EP-117 W3 — shared-governance ownership facilitators.
	mux.HandleFunc("POST /tools/deploy.manifest-add-consumer", h.handleManifestAddConsumer)
	mux.HandleFunc("POST /tools/deploy.manifest-transfer-owner", h.handleManifestTransferOwner)
	// Decision D (2026-08-29) — human-gated cross-workspace write delegation.
	mux.HandleFunc("POST /tools/deploy.manifest-set-write-delegation", h.handleManifestSetWriteDelegation)
	mux.HandleFunc("POST /tools/deploy.manifest-who-owns", h.handleManifestWhoOwns)
	mux.HandleFunc("POST /tools/deploy.manifest-owned-by", h.handleManifestOwnedBy)
	mux.HandleFunc("POST /tools/deploy.manifest-consumed-by", h.handleManifestConsumedBy)
	mux.HandleFunc("POST /tools/deploy.manifest-consumer-parity", h.handleManifestConsumerParity)
	mux.HandleFunc("POST /tools/deploy.manifest-validate", h.handleManifestValidate)
	mux.HandleFunc("POST /tools/deploy.manifest-audit", h.handleManifestAudit)
	mux.HandleFunc("POST /tools/deploy.reverse-engineer", h.handleReverseEngineer)
	mux.HandleFunc("POST /tools/deploy.reconcile-graph", h.handleReconcileGraph)
	mux.HandleFunc("POST /tools/deploy.runbook-compile", h.handleRunbookCompile)
	mux.HandleFunc("POST /tools/deploy.manifest-parity", h.handleManifestParity)
	mux.HandleFunc("POST /tools/deploy.manifest-patch", h.handleManifestPatch)
	mux.HandleFunc("POST /tools/deploy.manifest-retire", h.handleManifestRetire)
	mux.HandleFunc("POST /tools/deploy.manifest-add-env-var", h.handleManifestAddEnvVar)
	mux.HandleFunc("POST /tools/deploy.manifest-remove-env-var", h.handleManifestRemoveEnvVar)
	mux.HandleFunc("POST /tools/deploy.manifest-add-flag", h.handleManifestAddFlag)
	mux.HandleFunc("POST /tools/deploy.manifest-remove-flag", h.handleManifestRemoveFlag)
	mux.HandleFunc("POST /tools/deploy.manifest-add-service", h.handleManifestAddService)
	mux.HandleFunc("POST /tools/deploy.manifest-add-sa", h.handleManifestAddSA)
	mux.HandleFunc("POST /tools/deploy.manifest-add-iam", h.handleManifestAddIAM)
	mux.HandleFunc("POST /tools/deploy.manifest-set-network", h.handleManifestSetNetwork)
	mux.HandleFunc("POST /tools/deploy.manifest-add-subscription", h.handleManifestAddSubscription)
	mux.HandleFunc("POST /tools/deploy.manifest-remove-subscription", h.handleManifestRemoveSubscription)
	mux.HandleFunc("POST /tools/deploy.manifest-add-param", h.handleManifestAddParam)
	mux.HandleFunc("POST /tools/deploy.manifest-remove-param", h.handleManifestRemoveParam)
	mux.HandleFunc("POST /tools/deploy.manifest-set-workload", h.handleManifestSetWorkload)
	mux.HandleFunc("POST /tools/deploy.manifest-set-use-groups", h.handleManifestSetUseGroups)
}

// maskManifestSecrets returns a copy of m with all Secret=true EnvVar values
// replaced by "***". Called before writing a Manifest to an HTTP response to
// prevent leaking credentials stored in the manifest.
func maskManifestSecrets(m deploy.Manifest) deploy.Manifest {
	return deploy.MaskedManifest(m)
}

// ---------------------------------------------------------------------------
// Manifest handlers — all mask Secret EnvVar values before responding.
// ---------------------------------------------------------------------------

func (h *DeployHandlers) handleManifestSave(w http.ResponseWriter, r *http.Request) {
	var req manifestSaveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	m := fromManifestDTO(req.Manifest)
	if m.Service == "" || m.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and env are required")
		return
	}
	if msg := deploy.ValidateWorkloadType(m.WorkloadType); msg != "" {
		httputil.WriteError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if refuseMaskedSecrets(w, m) {
		return
	}
	if err := h.manifest(r).Save(r.Context(), m); err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *DeployHandlers) handleManifestGet(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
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
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

// manifestListItem is the slim stub returned by deploy.manifest-list.
// Use deploy.manifest-get for the full manifest.
type manifestListItem struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Image   string `json:"image"`
}

func (h *DeployHandlers) handleManifestList(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	manifests, err := h.manifest(r).List(r.Context(), deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	items := make([]manifestListItem, len(manifests))
	for i, m := range manifests {
		items[i] = manifestListItem{Service: m.Service, Env: string(m.Env), Image: m.Image}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

func (h *DeployHandlers) handleManifestValidate(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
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
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"problems": problems, "valid": len(problems) == 0})
}

func (h *DeployHandlers) handleManifestAudit(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	findings, err := h.manifest(r).Audit(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"findings": findings})
}

// gateEnvVarKey enforces the EP-117 governance gate for a single env var key
// when the IaC config checker is active for the request. It returns
// (statusCode, message) with statusCode==0 when the key passes (or no gate is
// configured), so callers can short-circuit with the returned HTTP error.
func (h *DeployHandlers) gateEnvVarKey(r *http.Request, key, env string) (int, string) {
	c := h.iacConfig(r)
	if c == nil {
		return 0, ""
	}
	ok, err := c.HasEntry(r.Context(), key, env)
	if err != nil {
		return http.StatusInternalServerError, "registry check failed: " + err.Error()
	}
	if !ok {
		return http.StatusUnprocessableEntity,
			"env var " + key + " não tem registro de governança — execute iac_config-manage action=upsert primeiro com description, owner e justification"
	}
	return 0, ""
}

// handleManifestAddEnvVar adds one env var (env_var) or, when env_vars is
// present, a batch of them atomically. The batch form takes precedence.
func (h *DeployHandlers) handleManifestAddEnvVar(w http.ResponseWriter, r *http.Request) {
	var req manifestEnvVarReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	if len(req.EnvVars) > 0 {
		h.addEnvVarsBulk(w, r, req)
		return
	}
	if req.EnvVar.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and env_var.key (or env_vars) are required")
		return
	}
	if code, msg := h.gateEnvVarKey(r, req.EnvVar.Key, req.Env); code != 0 {
		httputil.WriteError(w, code, msg)
		return
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	ev := deploy.EnvVar{Key: req.EnvVar.Key, Value: req.EnvVar.Value, Secret: req.EnvVar.Secret}
	m, err := h.manifest(r).AddEnvVar(r.Context(), req.Service, deploy.Env(req.Env), ev)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-env-var"},
	})
}

// addEnvVarsBulk validates and adds every entry in req.EnvVars atomically. It
// rejects the whole batch (no partial mutation) when any key is empty,
// duplicated within the batch, or missing its EP-117 governance registro.
func (h *DeployHandlers) addEnvVarsBulk(w http.ResponseWriter, r *http.Request, req manifestEnvVarReq) {
	seen := make(map[string]bool, len(req.EnvVars))
	evs := make([]deploy.EnvVar, 0, len(req.EnvVars))
	for i, in := range req.EnvVars {
		if in.Key == "" {
			httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("env_vars[%d].key is required", i))
			return
		}
		if seen[in.Key] {
			httputil.WriteError(w, http.StatusBadRequest, "duplicate key in batch: "+in.Key)
			return
		}
		seen[in.Key] = true
		if code, msg := h.gateEnvVarKey(r, in.Key, req.Env); code != 0 {
			httputil.WriteError(w, code, msg)
			return
		}
		evs = append(evs, deploy.EnvVar{Key: in.Key, Value: in.Value, Secret: in.Secret})
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true, "count": len(evs)})
		return
	}
	m, err := h.manifest(r).AddEnvVars(r.Context(), req.Service, deploy.Env(req.Env), evs)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-env-var"},
	})
}

func (h *DeployHandlers) handleManifestRemoveEnvVar(w http.ResponseWriter, r *http.Request) {
	var req manifestEnvVarReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and key are required")
		return
	}
	m, err := h.manifest(r).RemoveEnvVar(r.Context(), req.Service, deploy.Env(req.Env), req.Key)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestAddFlag(w http.ResponseWriter, r *http.Request) {
	var req manifestFlagReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Flag.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and flag.name are required")
		return
	}
	m, err := h.manifest(r).AddFlag(r.Context(), req.Service, deploy.Env(req.Env),
		deploy.Flag{Name: req.Flag.Name, Enabled: req.Flag.Enabled})
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-flag"},
	})
}

func (h *DeployHandlers) handleManifestRemoveFlag(w http.ResponseWriter, r *http.Request) {
	var req manifestFlagReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and name are required")
		return
	}
	m, err := h.manifest(r).RemoveFlag(r.Context(), req.Service, deploy.Env(req.Env), req.Name)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestAddService(w http.ResponseWriter, r *http.Request) {
	var req manifestServiceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.ServiceSpec.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and service_spec.name are required")
		return
	}
	if c := h.iacConfig(r); c != nil {
		ok, err := c.HasEntry(r.Context(), req.ServiceSpec.Name, req.Env)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "registry check failed: "+err.Error())
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusUnprocessableEntity,
				"service "+req.ServiceSpec.Name+" has no governance record. First run iac_config-manage action=upsert with description, owner and justification")
			return
		}
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	svc := deploy.ServiceSpec{Name: req.ServiceSpec.Name, Version: req.ServiceSpec.Version}
	m, err := h.manifest(r).AddService(r.Context(), req.Service, deploy.Env(req.Env), svc)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-service"},
	})
}

func (h *DeployHandlers) handleManifestAddSA(w http.ResponseWriter, r *http.Request) {
	var req manifestSAReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.ServiceAccount == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and service_account are required")
		return
	}
	m, err := h.manifest(r).AddServiceAccount(r.Context(), req.Service, deploy.Env(req.Env), req.ServiceAccount)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-sa"},
	})
}

func (h *DeployHandlers) handleManifestAddIAM(w http.ResponseWriter, r *http.Request) {
	var req manifestIAMReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Binding.Member == "" || req.Binding.Role == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service, binding.member, and binding.role are required")
		return
	}
	b := deploy.IAMBinding{Member: req.Binding.Member, Role: req.Binding.Role}
	m, err := h.manifest(r).AddIAM(r.Context(), req.Service, deploy.Env(req.Env), b)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deprecatedManifestDTO{
		manifestDTO: toManifestDTO(maskManifestSecrets(m)),
		Deprecated:  map[string]string{"migrate_to": "deploy.manifest-patch", "op": "add-iam"},
	})
}

func (h *DeployHandlers) handleManifestSetNetwork(w http.ResponseWriter, r *http.Request) {
	var req manifestNetworkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	net := deploy.NetworkSpec{VPC: req.Network.VPC, Subnet: req.Network.Subnet, IngressInternal: req.Network.IngressInternal}
	m, err := h.manifest(r).SetNetwork(r.Context(), req.Service, deploy.Env(req.Env), net)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestSetWorkload(w http.ResponseWriter, r *http.Request) {
	var req manifestWorkloadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	wl := deploy.WorkloadSpec{
		CPU: req.Workload.CPU, Memory: req.Workload.Memory,
		MinInstances: req.Workload.MinInstances, MaxInstances: req.Workload.MaxInstances,
	}
	m, err := h.manifest(r).SetWorkload(r.Context(), req.Service, deploy.Env(req.Env), wl)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}

func (h *DeployHandlers) handleManifestSetUseGroups(w http.ResponseWriter, r *http.Request) {
	var req manifestUseGroupsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	m, err := h.manifest(r).SetUseGroups(r.Context(), req.Service, deploy.Env(req.Env), req.UseGroups)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(m)))
}
