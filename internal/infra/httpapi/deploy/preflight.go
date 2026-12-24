package deployhttp

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type preflightReq struct {
	WorkspaceID string `json:"workspace_id"`
	Service     string `json:"service,omitempty"`
	Env         string `json:"env,omitempty"`
	PipelineID  string `json:"pipeline_id,omitempty"`
}

type preflightCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "ok" | "will-create" | "warn" | "fail" | "skip"
	Detail string `json:"detail,omitempty"`
}

type preflightResp struct {
	OK     bool             `json:"ok"`
	Checks []preflightCheck `json:"checks"`
}

// handlePreflight aggregates manifest validation and gate checks into a single
// pre-deploy safety report. workspace_id is required; service+env trigger
// manifest validation; pipeline_id triggers blocking-gate inspection.
func (h *DeployHandlers) handlePreflight(w http.ResponseWriter, r *http.Request) {
	var req preflightReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	checks := make([]preflightCheck, 0, 2)
	allOK := true

	// Manifest validation — only when service+env are both supplied.
	if req.Service != "" && req.Env != "" {
		problems, err := h.manifest(r).Validate(r.Context(), req.Service, deploy.Env(req.Env))
		switch {
		case err != nil:
			checks = append(checks, preflightCheck{Name: "manifest-validation", Status: "fail", Detail: err.Error()})
			allOK = false
		case len(problems) > 0:
			checks = append(checks, preflightCheck{
				Name:   "manifest-validation",
				Status: "fail",
				Detail: strings.Join(problems, "; "),
			})
			allOK = false
		default:
			checks = append(checks, preflightCheck{Name: "manifest-validation", Status: "ok"})
		}
	} else {
		checks = append(checks, preflightCheck{Name: "manifest-validation", Status: "skip", Detail: "service and env not provided"})
	}

	// Manifest key-parity across envs (EP-115 W2) — blocking. Only when
	// service+env are supplied: fails if this env misses a key present in a
	// peer env of the same service (the qa.yaml-incompleto class). Peers are
	// scoped to the workspace's ACTIVE promotion corridor (W4) — an env
	// outside the corridor (e.g. qa/staging under acme-api's dev→prod) never
	// counts as peer noise.
	if req.Service != "" && req.Env != "" {
		manifests, err := h.manifest(r).List(r.Context(), "")
		lad, lerr := h.activeLadder(r)
		switch {
		case err != nil:
			checks = append(checks, preflightCheck{Name: "manifest-parity", Status: "fail", Detail: err.Error()})
			allOK = false
		case lerr != nil:
			checks = append(checks, preflightCheck{Name: "manifest-parity", Status: "fail", Detail: "promotion ladder: " + lerr.Error()})
			allOK = false
		default:
			var missing []string
			for _, v := range deploy.CheckKeyParity(lad.Filter(manifests)).Violations {
				if v.Service == req.Service && v.Env == req.Env {
					missing = v.MissingKeys
				}
			}
			if len(missing) > 0 {
				checks = append(checks, preflightCheck{Name: "manifest-parity", Status: "fail",
					Detail: "env missing keys present in peer envs: " + strings.Join(missing, ", ")})
				allOK = false
			} else {
				checks = append(checks, preflightCheck{Name: "manifest-parity", Status: "ok"})
			}
		}
	} else {
		checks = append(checks, preflightCheck{Name: "manifest-parity", Status: "skip", Detail: "service and env not provided"})
	}

	// Config value-source (EP-115 W5) — blocking. Each manifest env-var whose
	// key is infra-derived (in the value-source catalog) MUST resolve to a value
	// from the ICG graph; an unresolvable key would be hand-typed/stale (the
	// "deploy burro" class). Only runs when the resolver is wired and service+env
	// are supplied.
	if h.d.Config != nil && req.Service != "" && req.Env != "" {
		m, err := h.manifest(r).Get(r.Context(), req.Service, deploy.Env(req.Env))
		if err != nil {
			checks = append(checks, preflightCheck{Name: "config-value-source", Status: "fail", Detail: err.Error()})
			allOK = false
		} else {
			catalog := make(map[string]bool)
			for _, k := range h.d.Config.CatalogKeys() {
				catalog[k] = true
			}
			var used []string
			for _, ev := range m.EnvVars {
				if catalog[ev.Key] {
					used = append(used, ev.Key)
				}
			}
			switch {
			case len(used) == 0:
				checks = append(checks, preflightCheck{Name: "config-value-source", Status: "ok", Detail: "no infra-derived keys in manifest"})
			default:
				resolved, _, rerr := h.d.Config.ResolveConfig(r.Context(), req.Env)
				if rerr != nil {
					checks = append(checks, preflightCheck{Name: "config-value-source", Status: "fail", Detail: rerr.Error()})
					allOK = false
					break
				}
				var unresolvable []string
				for _, k := range used {
					if _, ok := resolved[k]; !ok {
						unresolvable = append(unresolvable, k)
					}
				}
				sort.Strings(unresolvable)
				if len(unresolvable) > 0 {
					checks = append(checks, preflightCheck{Name: "config-value-source", Status: "fail",
						Detail: "infra-derived keys not resolvable from graph (declare source first): " + strings.Join(unresolvable, ", ")})
					allOK = false
				} else {
					checks = append(checks, preflightCheck{Name: "config-value-source", Status: "ok"})
				}
			}
		}
	} else {
		checks = append(checks, preflightCheck{Name: "config-value-source", Status: "skip", Detail: "resolver unavailable or service/env not provided"})
	}

	// Contract required-env (CD-CONTRACT-REQUIRED-ENV) — blocking. Env keys
	// canonical contracts declare for this service must be in the manifest.
	// See preflight_required_env.go.
	if req.Service != "" && req.Env != "" {
		reqCheck, reqOK := h.contractRequiredEnvCheck(r, req.Service, deploy.Env(req.Env))
		checks = append(checks, reqCheck)
		if !reqOK {
			allOK = false
		}
	} else {
		checks = append(checks, preflightCheck{Name: "contract-required-env", Status: "skip", Detail: "service and env not provided"})
	}

	// Cloud-real checks (CD-DEPLOY-PREFLIGHT-CLOUD W2) — blocking. The five
	// checks (apis, secrets, service-account, image, drift) run against the
	// project registered for the env in the scope workspace; resources the
	// deployment runbook creates come back as will-create and never block.
	// See preflight_cloud_checks.go.
	if req.Service != "" && req.Env != "" {
		cloudChecks, cloudOK := h.cloudPreflightChecks(r, req.Service, deploy.Env(req.Env))
		checks = append(checks, cloudChecks...)
		if !cloudOK {
			allOK = false
		}
	} else {
		checks = append(checks, preflightCheck{Name: "cloud-preflight", Status: "skip", Detail: "service and env not provided"})
	}

	// Secret source declared (CD-DEPLOY-PASS-SECRETS-VAULT) — blocking. Todo
	// secret do manifest precisa de caminho declarado no cofre humano; o core
	// nunca lê o valor. Ver preflight_secret_source.go.
	if req.Service != "" && req.Env != "" {
		secretCheck, secretOK := h.secretSourceDeclaredCheck(r, req.Service, deploy.Env(req.Env))
		checks = append(checks, secretCheck)
		if !secretOK {
			allOK = false
		}
	} else {
		checks = append(checks, preflightCheck{Name: secretSourceCheck, Status: "skip", Detail: "service and env not provided"})
	}

	// Param reference declared (CD-DEPLOY-MANIFEST-PARAM-GOVERNANCE-GATE) —
	// blocking. Todo ParamRef do manifest precisa de reference declarada no
	// registry, batendo com a do manifest. Ver preflight_param_source.go.
	if req.Service != "" && req.Env != "" {
		paramCheck, paramOK := h.paramReferenceDeclaredCheck(r, req.Service, deploy.Env(req.Env))
		checks = append(checks, paramCheck)
		if !paramOK {
			allOK = false
		}
	} else {
		checks = append(checks, preflightCheck{Name: paramReferenceCheck, Status: "skip", Detail: "service and env not provided"})
	}

	// Shared-resource checks (CD-DEPLOY-SHARED-CHECKS) — os dois primeiros
	// bloqueiam; o de evolução é finding (warn). Ver preflight_shared_checks.go.
	if req.Service != "" && req.Env != "" {
		sharedChecks, sharedOK := h.sharedResourceChecks(r, req.Service, deploy.Env(req.Env))
		checks = append(checks, sharedChecks...)
		if !sharedOK {
			allOK = false
		}
	} else {
		checks = append(checks, preflightCheck{Name: sharedMissingCheck, Status: "skip", Detail: "service and env not provided"})
	}

	// Contract evolution-gate (CD-CONTRACT-C2) — best-effort, non-blocking.
	// Reports whether a NEW dependent registered after a contract's last
	// (non-breaking-declared) published version — see WorkspaceGateService
	// godoc for why this replays differently from EvolutionGateService (C1).
	// Never flips allOK: a contract gate "Blocked" is a finding about the
	// contract's last registered change, not a deploy failure — the pipeline
	// consuming this report decides what to do with it (card AC).
	if h.d.ContractGate != nil {
		findings, err := h.d.ContractGate.CheckWorkspace(r.Context(), req.WorkspaceID)
		switch {
		case err != nil:
			checks = append(checks, preflightCheck{Name: "contract-evolution-gate", Status: "warn", Detail: err.Error()})
		case len(findings) == 0:
			checks = append(checks, preflightCheck{Name: "contract-evolution-gate", Status: "ok", Detail: "no contracts registered for workspace"})
		default:
			var blocked, advisory []string
			for _, f := range findings {
				if f.Decision == "blocked" {
					blocked = append(blocked, fmt.Sprintf("%s (%d consumidor(es), sugerido %s)", f.ContractID, f.ConsumerCount, f.SuggestedVersion))
				} else {
					advisory = append(advisory, f.ContractID)
				}
			}
			if len(blocked) > 0 {
				detail := "blocked: " + strings.Join(blocked, "; ")
				if len(advisory) > 0 {
					detail += " | advisory: " + strings.Join(advisory, ", ")
				}
				checks = append(checks, preflightCheck{Name: "contract-evolution-gate", Status: "warn", Detail: detail})
			} else {
				checks = append(checks, preflightCheck{Name: "contract-evolution-gate", Status: "ok",
					Detail: fmt.Sprintf("%d contrato(s) advisory: %s", len(advisory), strings.Join(advisory, ", "))})
			}
		}
	} else {
		checks = append(checks, preflightCheck{Name: "contract-evolution-gate", Status: "skip", Detail: "contract gate unavailable"})
	}

	// preflightOK captures the verdict of the PREFLIGHT checks alone (data +
	// cloud). The gate-check below inspects the pipeline's other gates —
	// including the canonical `preflight` gate itself — so folding it into the
	// recorded outcome would latch a failed gate forever (review Critical:
	// run 1 fails → gate failed → run 2 green would still see itself blocking
	// and re-record failed).
	preflightOK := allOK

	// Gate check — only when a pipeline_id is supplied. The canonical
	// `preflight` gate is excluded: THIS run's fresh result supersedes it and
	// is re-recorded below.
	if req.PipelineID != "" {
		blocking, err := h.d.Gate.Blocking(r.Context(), req.PipelineID)
		if err == nil {
			others := blocking[:0]
			for _, g := range blocking {
				if g.Stage == deploy.StagePreflight && g.Name == depapp.PreflightGateName {
					continue
				}
				others = append(others, g)
			}
			blocking = others
		}
		switch {
		case err != nil:
			checks = append(checks, preflightCheck{Name: "gate-check", Status: "fail", Detail: err.Error()})
			allOK = false
		case len(blocking) > 0:
			checks = append(checks, preflightCheck{
				Name:   "gate-check",
				Status: "fail",
				Detail: fmt.Sprintf("%d blocking gate(s)", len(blocking)),
			})
			allOK = false
		default:
			checks = append(checks, preflightCheck{Name: "gate-check", Status: "ok"})
		}
	} else {
		checks = append(checks, preflightCheck{Name: "gate-check", Status: "skip", Detail: "pipeline_id not provided"})
	}

	// Preflight gate (CD-DEPLOY-PREFLIGHT-CLOUD W2-03) — with a pipeline_id
	// the PREFLIGHT outcome (preflightOK, never the gate-check aggregate) is
	// recorded as the canonical `preflight` gate: fail blocks Promote
	// (ErrGateBlocked) until a green re-run updates the gate or an operator
	// skips it with an audited justification (deploy_gate-skip). A recording
	// error fails the preflight itself — a gate that silently did not persist
	// would let a bad deploy through.
	if req.PipelineID != "" && h.d.PreflightGate != nil {
		g, err := h.d.PreflightGate.RecordPreflight(r.Context(), req.PipelineID, preflightOK, preflightEvidence(checks, preflightOK))
		if err != nil {
			checks = append(checks, preflightCheck{Name: "preflight-gate", Status: "fail", Detail: "gate record: " + err.Error()})
			allOK = false
		} else {
			checks = append(checks, preflightCheck{Name: "preflight-gate", Status: "ok",
				Detail: fmt.Sprintf("gate preflight %s no pipeline %s", g.Status, req.PipelineID)})
		}
	}

	httputil.WriteJSON(w, http.StatusOK, preflightResp{OK: allOK, Checks: checks})
}

// preflightEvidence summarises the check outcomes for the gate audit trail.
func preflightEvidence(checks []preflightCheck, ok bool) string {
	var fails, creates []string
	for _, c := range checks {
		switch c.Status {
		case "fail":
			fails = append(fails, c.Name)
		case "will-create":
			creates = append(creates, c.Name)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "deploy.preflight ok=%v (%d checks)", ok, len(checks))
	if len(fails) > 0 {
		b.WriteString("; fail: " + strings.Join(fails, ", "))
	}
	if len(creates) > 0 {
		b.WriteString("; will-create: " + strings.Join(creates, ", "))
	}
	return b.String()
}
