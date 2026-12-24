package deployhttp

// preflight_required_env.go — CD-CONTRACT-REQUIRED-ENV. Blocking preflight
// check `contract-required-env`: every env key a canonical contract declares
// as required for the target service must be declared in the manifest of
// (service, env). The declarative complement to the heuristic env-var-scan —
// closes the class where a contract-mandated key silently reaches runtime
// absent (real fail-open at acme-api, 2026-07-31).

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ContractRequiredEnvSvc resolves contractID → required env keys for a
// service across the governance group's contracts.
type ContractRequiredEnvSvc interface {
	RequiredEnvFor(ctx context.Context, owners []string, service string) (map[string][]string, error)
}

// contractRequiredEnvCheck runs the blocking check. ok=false only on missing
// keys or lookup failure; no declarations = ok nominal.
func (h *DeployHandlers) contractRequiredEnvCheck(r *http.Request, service string, env deploy.Env) (preflightCheck, bool) {
	const name = "contract-required-env"
	if h.d.RequiredEnv == nil {
		return preflightCheck{Name: name, Status: "skip", Detail: "contract required-env resolver unavailable"}, true
	}
	requestor, scope := h.requestorAndScope(r)
	required, err := h.d.RequiredEnv.RequiredEnvFor(r.Context(), []string{requestor, scope}, service)
	if err != nil {
		return preflightCheck{Name: name, Status: "fail", Detail: "required-env lookup: " + err.Error()}, false
	}
	if len(required) == 0 {
		return preflightCheck{Name: name, Status: "ok", Detail: "nenhum contrato declara required_env para o service"}, true
	}

	m, err := h.manifest(r).Get(r.Context(), service, env)
	if err != nil {
		return preflightCheck{Name: name, Status: "fail", Detail: "manifest read: " + err.Error()}, false
	}
	declared := map[string]bool{}
	for _, ev := range m.EnvVars {
		declared[ev.Key] = true
	}

	var violations []string
	contractIDs := make([]string, 0, len(required))
	for id := range required {
		contractIDs = append(contractIDs, id)
	}
	sort.Strings(contractIDs)
	for _, id := range contractIDs {
		var missing []string
		for _, k := range required[id] {
			if !declared[k] {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			violations = append(violations, id+": "+strings.Join(missing, ", "))
		}
	}
	if len(violations) > 0 {
		return preflightCheck{Name: name, Status: "fail",
			Detail: "env exigida por contrato ausente do manifest — " + strings.Join(violations, " | ")}, false
	}
	return preflightCheck{Name: name, Status: "ok"}, true
}
