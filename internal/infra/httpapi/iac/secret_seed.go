package iachttp

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// secretSeedRequest is the POST body for iac.secret-seed.
type secretSeedRequest struct {
	Env     string `json:"env"`
	Project string `json:"project"`
	DryRun  bool   `json:"dry_run"`
}

// secretSeedResponse is the response envelope for iac.secret-seed.
type secretSeedResponse struct {
	Results []SeedResult  `json:"results"`
	Summary seedSummary   `json:"summary"`
}

type seedSummary struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"` // already_exists or would_create
	Errors  int `json:"errors"`
}

// handleSecretSeed implements POST /tools/iac.secret-seed.
// It lists ConfigKeys{Secret:true} for the given env, then seeds each into
// GCP Secret Manager via the injected IaCSecretSeeder factory.
func (h *IaCHandlers) handleSecretSeed(w http.ResponseWriter, r *http.Request) {
	var req secretSeedRequest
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
	if h.d.SecretSeederFactory == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "secret seeder not configured")
		return
	}

	keys, err := h.configSvc(r).List(r.Context(), env)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "list config keys: "+err.Error())
		return
	}

	var names []string
	for _, k := range keys {
		if k.Secret {
			names = append(names, k.Name)
		}
	}

	seeder := h.d.SecretSeederFactory(req.Project)
	if seeder == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "secret seeder unavailable for project: "+req.Project)
		return
	}
	results, err := seeder.SeedSecrets(r.Context(), names, req.DryRun)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "seed secrets: "+err.Error())
		return
	}

	resp := secretSeedResponse{Results: results, Summary: buildSeedSummary(results)}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func buildSeedSummary(results []SeedResult) seedSummary {
	var s seedSummary
	for _, r := range results {
		switch r.Status {
		case SeedCreated:
			s.Created++
		case SeedAlreadyExists, SeedWouldCreate:
			s.Skipped++
		case SeedError:
			s.Errors++
		}
	}
	return s
}
