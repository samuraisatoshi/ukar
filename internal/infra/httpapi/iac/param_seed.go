package iachttp

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// paramSeedRequest is the POST body for iac.param-seed.
type paramSeedRequest struct {
	Env     string `json:"env"`
	Project string `json:"project"`
	DryRun  bool   `json:"dry_run"`
}

// paramSeedResponse is the response envelope for iac.param-seed.
type paramSeedResponse struct {
	Results []SeedResult `json:"results"`
	Summary seedSummary  `json:"summary"`
}

// handleParamSeed implements POST /tools/iac.param-seed.
// It lists ConfigKeys{Secret:false, Value≠""} for the given env, then seeds each
// into GCP Parameter Manager via the injected IaCParamSeeder factory.
func (h *IaCHandlers) handleParamSeed(w http.ResponseWriter, r *http.Request) {
	var req paramSeedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}

	env := iac.ConfigEnv(strings.TrimSpace(req.Env))
	if !env.Valid() {
		httputil.WriteError(w, http.StatusBadRequest, invalidEnvErrMsg)
		return
	}
	if strings.TrimSpace(req.Project) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project is required")
		return
	}
	if h.d.ParamSeederFactory == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "param seeder not configured")
		return
	}

	keys, err := h.configSvc(r).List(r.Context(), env)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "list config keys: "+err.Error())
		return
	}

	var pairs []NameValue
	for _, k := range keys {
		if !k.Secret && k.Value != "" {
			pairs = append(pairs, NameValue{Name: k.Name, Value: k.Value})
		}
	}

	seeder := h.d.ParamSeederFactory(req.Project)
	if seeder == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "param seeder unavailable for project: "+req.Project)
		return
	}
	results, err := seeder.SeedParams(r.Context(), pairs, req.DryRun)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "seed params: "+err.Error())
		return
	}

	resp := paramSeedResponse{Results: results, Summary: buildSeedSummary(results)}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
