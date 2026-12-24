package deployhttp

// preflight_param_source.go — CD-DEPLOY-MANIFEST-PARAM-GOVERNANCE-GATE. Check
// `param-reference-declared`: every ParamRef.Key referenced by the manifest
// needs a DECLARED reference in the registry, and the manifest's Reference for
// that key must MATCH the declared one (exact string comparison — never
// normalised/fuzzy, this is an authorization gate, not a best-effort check).
//
// This closes a gap the write-time gate in manifest_param.go cannot: that gate
// only checks that Key has SOME EP-117 governance entry (mirroring
// add-env-var), so nothing ties the submitted Reference to what governance
// actually authorised — a caller could register governance for
// llm_model_name once and later point Reference at an unrelated resource in
// any project, and every write-time gate would still pass. Mirrors
// preflight_secret_source.go's secret-source-declared, but that check has no
// need for a match step (a manifest EnvVar carries no separate "declared
// value" to diverge from); here Reference lives on the manifest and can
// diverge from governance, so comparing is the actual fix.

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

const (
	paramReferenceCheck = "param-reference-declared"
	// paramReferencePrefix isola as declarações no namespace do registry.
	paramReferencePrefix = "param-reference."
)

// ParamReferenceCatalog lê as declarações de reference de ParamRef de um env
// (ISP: o handler depende só disto; a composition root satisfaz com o
// iac_config, mesmo registry usado por SecretSourceCatalog).
//
// CUIDADO: este padrão lê ConfigKey.Value EM CLARO (nunca mascarado) porque
// reference não é secret. Nunca reusar este adapter/interface pra ler valor de
// secret — para isso o padrão correto é SecretSourceCatalog, que só declara
// PATH (nunca o valor em si).
type ParamReferenceCatalog interface {
	// ParamReferences devolve key → reference declarada.
	ParamReferences(ctx context.Context, env deploy.Env) (map[string]string, error)
}

// paramReferenceDeclaredCheck reporta ParamRef sem reference declarada, ou com
// reference divergente da declarada. Sem catálogo configurado o check é skip —
// um ok sem ter consultado nada seria falso verde.
func (h *DeployHandlers) paramReferenceDeclaredCheck(r *http.Request, service string, env deploy.Env) (preflightCheck, bool) {
	if h.d.ParamReferenceFactory == nil {
		return preflightCheck{Name: paramReferenceCheck, Status: "skip", Detail: "catálogo de reference de params não configurado"}, true
	}
	ctx := r.Context()
	m, err := h.manifest(r).Get(ctx, service, env)
	if err != nil {
		return preflightCheck{Name: paramReferenceCheck, Status: "fail", Detail: "manifest read: " + err.Error()}, false
	}
	if len(m.Params) == 0 {
		return preflightCheck{Name: paramReferenceCheck, Status: "ok", Detail: "manifest não referencia params"}, true
	}

	requestor, _ := h.requestorAndScope(r)
	declared, err := h.d.ParamReferenceFactory(requestor).ParamReferences(ctx, env)
	if err != nil {
		return preflightCheck{Name: paramReferenceCheck, Status: "fail", Detail: "catálogo de reference: " + err.Error()}, false
	}

	var undeclared, mismatched []string
	for _, p := range m.Params {
		ref, ok := declared[p.Key]
		ref = strings.TrimSpace(ref)
		if !ok || ref == "" {
			undeclared = append(undeclared, p.Key)
			continue
		}
		// TrimSpace both sides: add-param does not itself trim Reference, so a
		// trailing/leading space would otherwise produce a "mismatch" between
		// two values that render identically in the failure detail — a real
		// diagnostics trap, not a real divergence.
		if manifestRef := strings.TrimSpace(p.Reference); ref != manifestRef {
			mismatched = append(mismatched, p.Key+" (declarado="+ref+", manifest="+manifestRef+")")
		}
	}
	sort.Strings(undeclared)
	sort.Strings(mismatched)

	switch {
	case len(undeclared) > 0 || len(mismatched) > 0:
		var parts []string
		if len(undeclared) > 0 {
			parts = append(parts, "sem reference declarada: "+strings.Join(undeclared, ", ")+
				" — declare com iac.config-manage upsert name=\""+paramReferencePrefix+"<key>\" value=\"<reference>\"")
		}
		if len(mismatched) > 0 {
			parts = append(parts, "reference divergente da governada: "+strings.Join(mismatched, "; "))
		}
		return preflightCheck{Name: paramReferenceCheck, Status: "fail", Detail: strings.Join(parts, " | ")}, false
	default:
		return preflightCheck{Name: paramReferenceCheck, Status: "ok"}, true
	}
}

// ParseParamReferenceEntry traduz uma entrada do registry em (key, reference).
// ok=false quando a entrada não é uma declaração de reference — o chamador
// ignora silenciosamente as demais chaves do env.
func ParseParamReferenceEntry(name, value string) (string, string, bool) {
	if !strings.HasPrefix(name, paramReferencePrefix) {
		return "", "", false
	}
	key := strings.TrimSpace(strings.TrimPrefix(name, paramReferencePrefix))
	reference := strings.TrimSpace(value)
	if key == "" || reference == "" {
		return "", "", false
	}
	return key, reference, true
}
