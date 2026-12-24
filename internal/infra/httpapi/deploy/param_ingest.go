package deployhttp

// param_ingest.go — CD-DEPLOY-PARAM-REGISTRY-INGEST. POST
// /tools/deploy.param-ingest: deterministic TS×TF ingest into the iac_config
// registry. Receives the SOURCE CONTENTS (CLI-agnostic — the calling session
// reads its own repo files), reports divergences as nominal findings, and
// (apply=true) upserts one registry entry per (param, env of the active
// promotion corridor) with the materialized value and the derivation rule as
// description. The seed plan in the response is create-only and HUMAN-GATED.

import (
	"context"
	"net/http"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ParamRegistryUpserter is the slice of the iac_config service this handler
// needs (ISP) — satisfied by iacapp.ConfigService via composition-root adapter.
type ParamRegistryUpserter interface {
	UpsertConfig(ctx context.Context, name, env, value string, secret bool, description, owner, justification string) error
}

type paramIngestReq struct {
	SeedsTS      string            `json:"seeds_ts"`
	ParamsTF     string            `json:"params_tf,omitempty"`
	Envs         []string          `json:"envs,omitempty"` // default: corredor ativo do workspace
	Apply        bool              `json:"apply,omitempty"`
	Project      string            `json:"project,omitempty"` // p/ seed plan (default acme-api-<env>)
	PromptHashes map[string]string `json:"prompt_hashes,omitempty"`
}

type paramIngestResp struct {
	depapp.ParamIngestReport
	Envs     []string            `json:"envs"`
	Upserted int                 `json:"upserted"`
	SeedPlan map[string][]string `json:"seed_plan,omitempty"`
}

func (h *DeployHandlers) handleParamIngest(w http.ResponseWriter, r *http.Request) {
	var req paramIngestReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SeedsTS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "seeds_ts (the content of parameter-seeds.ts) is required")
		return
	}

	report := depapp.IngestParams(req.SeedsTS, req.ParamsTF)
	entries := report.Entries
	if !hasTSEntry(entries) {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "nenhum ParamSeed reconhecido em seeds_ts — formato esperado { name: \"...\", value: ... }")
		return
	}

	envs := req.Envs
	if len(envs) == 0 {
		lad, err := h.activeLadder(r)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "promotion ladder: "+err.Error())
			return
		}
		for _, e := range lad {
			envs = append(envs, string(e))
		}
	}

	resp := paramIngestResp{ParamIngestReport: report, Envs: envs, SeedPlan: map[string][]string{}}
	for _, env := range envs {
		resp.SeedPlan[env] = depapp.SeedPlan(entries, env, projectFor(req.Project, env))
	}

	if req.Apply {
		if h.d.ParamRegistryFactory == nil {
			httputil.WriteError(w, http.StatusServiceUnavailable, "param registry writer not configured")
			return
		}
		ws := r.Header.Get("X-Ukar-Workspace")
		if ws == "" {
			ws = h.d.BootWorkspaceID
		}
		registry := h.d.ParamRegistryFactory(ws)
		for _, e := range entries {
			for _, env := range envs {
				value, _ := depapp.MaterializeParam(e, env, projectFor(req.Project, env))
				if e.Kind == depapp.ParamPromptRef {
					if hash, ok := req.PromptHashes[e.Name]; ok && hash != "" {
						value += "#" + hash
					}
				}
				if err := registry.UpsertConfig(r.Context(), e.Name, env, value, false,
					depapp.RuleString(e),
					"deploy-param-registry",
					"CD-DEPLOY-PARAM-REGISTRY-INGEST: ingest determinístico parameter-seeds.ts×gcp-parameters.tf — fórmula vive no registry (platform-owned)"); err != nil {
					httputil.WriteError(w, http.StatusInternalServerError, "upsert "+e.Name+"/"+env+": "+err.Error())
					return
				}
				resp.Upserted++
			}
		}
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

// projectFor resolve o project do env — o override do request vale para todos
// os envs (chamada single-env); sem override, a convenção acme-api-<env>.
func projectFor(override, env string) string {
	if override != "" {
		return override
	}
	return "acme-api-" + env
}

// hasTSEntry garante que seeds_ts foi de fato reconhecido: um ingest onde só
// o TF produziu entradas significa que o parser do TS não casou nada.
func hasTSEntry(entries []depapp.ParamEntry) bool {
	for _, e := range entries {
		if e.Origin != depapp.OriginTF {
			return true
		}
	}
	return false
}
