package deployhttp

// preflight_secret_source.go — CD-DEPLOY-PASS-SECRETS-VAULT. Check
// `secret-source-declared`: todo secret referenciado pelo manifest precisa de
// FONTE declarada no catálogo (caminho no cofre humano pass+GnuPG).
//
// O catálogo guarda `secret-source.<nome>` = `pass:<path>` no iac_config do
// workspace — path, nunca valor. O core não lê o cofre; ele só verifica que
// alguém declarou de onde o valor virá, para que o seed/rotação/DR sejam
// reprodutíveis em vez de conhecimento tribal.

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

const (
	secretSourceCheck = "secret-source-declared"
	// secretSourcePrefix isola as declarações no namespace do registry.
	secretSourcePrefix = "secret-source."
	// vaultRefPrefix marca o cofre da referência guardada no registry.
	vaultRefPrefix = "pass:"
)

// SecretSourceCatalog lê as declarações de fonte de secret de um env (ISP: o
// handler depende só disto; a composition root satisfaz com o iac_config).
type SecretSourceCatalog interface {
	// SecretSources devolve nome-do-secret → path no cofre.
	SecretSources(ctx context.Context, env deploy.Env) (map[string]string, error)
}

// secretSourceDeclaredCheck reporta secrets sem fonte declarada. Sem catálogo
// configurado o check é skip — um ok sem ter consultado nada seria falso verde.
func (h *DeployHandlers) secretSourceDeclaredCheck(r *http.Request, service string, env deploy.Env) (preflightCheck, bool) {
	if h.d.SecretSourceFactory == nil {
		return preflightCheck{Name: secretSourceCheck, Status: "skip", Detail: "catálogo de fontes de secret não configurado"}, true
	}
	ctx := r.Context()
	m, err := h.manifest(r).Get(ctx, service, env)
	if err != nil {
		return preflightCheck{Name: secretSourceCheck, Status: "fail", Detail: "manifest read: " + err.Error()}, false
	}
	names := deploy.ManifestSecretNames(m)
	if len(names) == 0 {
		return preflightCheck{Name: secretSourceCheck, Status: "ok", Detail: "manifest não referencia secrets"}, true
	}

	requestor, _ := h.requestorAndScope(r)
	sources, err := h.d.SecretSourceFactory(requestor).SecretSources(ctx, env)
	if err != nil {
		return preflightCheck{Name: secretSourceCheck, Status: "fail", Detail: "catálogo de fontes: " + err.Error()}, false
	}

	var undeclared, invalid []string
	for _, n := range names {
		path, ok := sources[n]
		if !ok || strings.TrimSpace(path) == "" {
			undeclared = append(undeclared, n)
			continue
		}
		if _, verr := deploy.NewSecretSource(n, path, ""); verr != nil {
			invalid = append(invalid, n+" ("+verr.Error()+")")
		}
	}
	sort.Strings(undeclared)
	sort.Strings(invalid)

	switch {
	case len(undeclared) > 0 || len(invalid) > 0:
		var parts []string
		if len(undeclared) > 0 {
			parts = append(parts, "sem fonte declarada: "+strings.Join(undeclared, ", ")+
				" — declare com iac.config-manage upsert name=\""+secretSourcePrefix+"<secret>\" value=\""+vaultRefPrefix+"<workspace>/<env>/<secret>\"")
		}
		if len(invalid) > 0 {
			parts = append(parts, "fonte inválida: "+strings.Join(invalid, "; "))
		}
		return preflightCheck{Name: secretSourceCheck, Status: "fail", Detail: strings.Join(parts, " | ")}, false
	default:
		return preflightCheck{Name: secretSourceCheck, Status: "ok"}, true
	}
}

// ParseSecretSourceEntry traduz uma entrada do registry em (nome, path).
// ok=false quando a entrada não é uma declaração de fonte — o chamador ignora
// silenciosamente as demais chaves do env.
func ParseSecretSourceEntry(name, value string) (string, string, bool) {
	if !strings.HasPrefix(name, secretSourcePrefix) {
		return "", "", false
	}
	secret := strings.TrimSpace(strings.TrimPrefix(name, secretSourcePrefix))
	path := strings.TrimSpace(value)
	if !strings.HasPrefix(path, vaultRefPrefix) {
		return "", "", false
	}
	path = strings.TrimSpace(strings.TrimPrefix(path, vaultRefPrefix))
	if secret == "" || path == "" {
		return "", "", false
	}
	return secret, path, true
}
