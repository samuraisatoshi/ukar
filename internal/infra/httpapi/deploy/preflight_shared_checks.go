package deployhttp

// preflight_shared_checks.go — CD-DEPLOY-SHARED-CHECKS (semântica) +
// CD-SHARED-RESOURCE-REGISTRY (fonte). Os 3 checks do modelo de recurso
// compartilhado (EP-117):
//
//  1. shared-resource-missing — recurso compartilhado consumido pelo serviço
//     que NÃO existe no project alvo é FAIL apontando o runbook de infra do
//     orquestrador. will-create só quando quem deploya é o DONO do recurso
//     (run composto) — em escopo isolado, um componente nunca cria infra de
//     outro workspace.
//  2. intrinsic-param-conflict — dois consumers declarando valores diferentes
//     para o mesmo parâmetro intrínseco é FAIL nominal com os dois workspaces
//     e o parâmetro.
//  3. shared-resource-evolution — parâmetro cujo valor no RECURSO divergiu do
//     que consumers ativos declaram: warn, na mesma semântica do
//     contract-evolution-gate — é um achado sobre a última mudança do recurso,
//     não uma falha DESTE deploy.
//
// A FONTE dos recursos é o grafo de infra (ICG), não manifests marcados
// platform-owned: a marcação não existe em lugar nenhum do banco, e recursos
// de plataforma (Secret Manager, Parameter Manager, bucket, topic) não têm
// manifest para marcar. Sem fonte configurada os checks respondem skip —
// nunca ok, que foi como esta família de checks nasceu inerte.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

const (
	sharedMissingCheck     = "shared-resource-missing"
	intrinsicConflictCheck = "intrinsic-param-conflict"
	sharedEvolutionCheck   = "shared-resource-evolution"
)

// SharedResourceSource lê os recursos compartilhados de um env (ISP: o handler
// depende só disto; a composition root satisfaz com o grafo ICG).
type SharedResourceSource interface {
	SharedResources(ctx context.Context, env deploy.Env) ([]deploy.SharedResource, error)
}

// sharedResourceChecks devolve os 3 checks e se eles liberam o deploy.
func (h *DeployHandlers) sharedResourceChecks(r *http.Request, service string, env deploy.Env) ([]preflightCheck, bool) {
	if h.d.SharedResourceFactory == nil {
		const detail = "grafo de recursos compartilhados não configurado"
		return []preflightCheck{
			{Name: sharedMissingCheck, Status: "skip", Detail: detail},
			{Name: intrinsicConflictCheck, Status: "skip", Detail: detail},
			{Name: sharedEvolutionCheck, Status: "skip", Detail: detail},
		}, true
	}

	ctx := r.Context()
	requestor, _ := h.requestorAndScope(r)

	all, err := h.d.SharedResourceFactory(requestor).SharedResources(ctx, env)
	if err != nil {
		detail := "grafo de recursos: " + err.Error()
		return []preflightCheck{
			{Name: sharedMissingCheck, Status: "fail", Detail: detail},
			{Name: intrinsicConflictCheck, Status: "fail", Detail: detail},
			{Name: sharedEvolutionCheck, Status: "warn", Detail: detail},
		}, false
	}

	consumed := deploy.SharedResourcesFor(all, service)
	if len(consumed) == 0 {
		const none = "nenhum recurso compartilhado consumido por este serviço"
		return []preflightCheck{
			{Name: sharedMissingCheck, Status: "ok", Detail: none},
			{Name: intrinsicConflictCheck, Status: "ok", Detail: none},
			{Name: sharedEvolutionCheck, Status: "ok", Detail: none},
		}, true
	}

	declared, derr := h.declaredValues(r, env)
	if derr != nil {
		detail := "manifests dos consumers: " + derr.Error()
		return []preflightCheck{
			{Name: sharedMissingCheck, Status: "fail", Detail: detail},
			{Name: intrinsicConflictCheck, Status: "fail", Detail: detail},
			{Name: sharedEvolutionCheck, Status: "warn", Detail: detail},
		}, false
	}

	missing, missingOK := missingCheck(requestor, consumed, graphWasDiscovered(all))
	conflict, conflictOK := conflictCheck(consumed, declared)
	evolution := evolutionCheck(consumed, declared)
	return []preflightCheck{missing, conflict, evolution}, missingOK && conflictOK
}

// declaredValues indexa, por serviço, os valores não-secret declarados nos
// manifests do env — é o que os consumers afirmam sobre o recurso.
// Chave secret fica de fora: comparar valor de secret vazaria a referência do
// segredo no detail do check.
func (h *DeployHandlers) declaredValues(r *http.Request, env deploy.Env) (map[string]map[string]string, error) {
	manifests, err := h.manifest(r).List(r.Context(), env)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]string, len(manifests))
	for _, m := range manifests {
		vals := make(map[string]string, len(m.EnvVars))
		for _, ev := range m.EnvVars {
			if !ev.Secret && ev.Key != "" {
				vals[ev.Key] = ev.Value
			}
		}
		out[m.Service] = vals
	}
	return out, nil
}

// graphWasDiscovered reporta se ALGUMA entidade do env carrega evidência de
// descoberta. Distinguir "a descoberta rodou e não achou" de "a descoberta
// nunca rodou" é o que separa um achado de um falso vermelho: sem essa
// distinção, um grafo populado só por derivação acusaria como ausente todo
// recurso que existe na cloud — e o operador aprenderia a ignorar o check.
func graphWasDiscovered(all []deploy.SharedResource) bool {
	for _, r := range all {
		if r.Discovered {
			return true
		}
	}
	return false
}

// missingCheck verifica se cada recurso compartilhado consumido existe de fato
// no project. Um recurso declarado por manifest mas nunca visto na cloud
// (Discovered=false) é ausente — desde que a descoberta tenha rodado para o
// env; caso contrário o check é skip, nunca fail.
func missingCheck(requestor string, consumed []deploy.SharedResource, discoveryRan bool) (preflightCheck, bool) {
	if !discoveryRan {
		return preflightCheck{Name: sharedMissingCheck, Status: "skip",
			Detail: "nenhuma entidade do env tem evidência de descoberta — rode icg.discover antes " +
				"(sem isso, 'declarado por manifest' seria confundido com 'ausente no project')"}, true
	}
	var absent, willCreate []string
	for _, res := range consumed {
		if res.Discovered {
			continue
		}
		if res.OwnedBy(requestor) {
			// run composto: quem deploya é o dono — o runbook dele cria
			willCreate = append(willCreate, res.Type+"/"+res.Name)
			continue
		}
		absent = append(absent, fmt.Sprintf("%s/%s (dono %s)", res.Type, res.Name, ownerLabel(res)))
	}
	sort.Strings(absent)
	sort.Strings(willCreate)

	switch {
	case len(absent) > 0:
		return preflightCheck{Name: sharedMissingCheck, Status: "fail",
			Detail: "recurso compartilhado ausente no project: " + strings.Join(absent, ", ") +
				" — rode o runbook de infra compartilhada do orquestrador antes deste deploy (escopo service não cria infra de outro workspace)"}, false
	case len(willCreate) > 0:
		return preflightCheck{Name: sharedMissingCheck, Status: "will-create",
			Detail: "recurso compartilhado do próprio dono ausente — o run composto cria: " + strings.Join(willCreate, ", ")}, true
	default:
		return preflightCheck{Name: sharedMissingCheck, Status: "ok"}, true
	}
}

// conflictCheck procura, para cada recurso compartilhado, um parâmetro
// intrínseco cujos consumers declaram valores diferentes ENTRE SI.
func conflictCheck(consumed []deploy.SharedResource, declared map[string]map[string]string) (preflightCheck, bool) {
	var conflicts []string
	for _, res := range consumed {
		for _, key := range sortedKeys(res.Params) {
			byValue := map[string]string{} // valor → primeiro serviço que o declarou
			for _, consumer := range res.Consumers {
				v, ok := declared[consumer][key]
				if !ok {
					continue
				}
				if _, seen := byValue[v]; !seen {
					byValue[v] = consumer
				}
			}
			if len(byValue) < 2 {
				continue
			}
			conflicts = append(conflicts, fmt.Sprintf("%s/%s.%s: %s", res.Type, res.Name, key, renderDeclared(byValue)))
		}
	}
	if len(conflicts) == 0 {
		return preflightCheck{Name: intrinsicConflictCheck, Status: "ok"}, true
	}
	sort.Strings(conflicts)
	return preflightCheck{Name: intrinsicConflictCheck, Status: "fail",
		Detail: "valores conflitantes para parâmetro intrínseco de recurso compartilhado — " +
			strings.Join(conflicts, " | ") + " — split em dois recursos ou consenso do owner"}, false
}

// evolutionCheck reporta parâmetro cujo valor NO RECURSO divergiu do declarado
// por consumers ativos: mudança que exige notificação + aprovação do owner.
func evolutionCheck(consumed []deploy.SharedResource, declared map[string]map[string]string) preflightCheck {
	var findings []string
	for _, res := range consumed {
		for _, key := range sortedKeys(res.Params) {
			owner := res.Params[key]
			var stale []string
			for _, consumer := range res.Consumers {
				if v, ok := declared[consumer][key]; ok && v != owner {
					stale = append(stale, consumer)
				}
			}
			if len(stale) == 0 {
				continue
			}
			sort.Strings(stale)
			findings = append(findings, fmt.Sprintf("%s/%s.%s divergente em %d consumer(s) ativo(s): %s",
				res.Type, res.Name, key, len(stale), strings.Join(stale, ", ")))
		}
	}
	if len(findings) == 0 {
		return preflightCheck{Name: sharedEvolutionCheck, Status: "ok"}
	}
	sort.Strings(findings)
	return preflightCheck{Name: sharedEvolutionCheck, Status: "warn",
		Detail: "parâmetro intrínseco mudou com consumers ativos — notifique e obtenha aprovação do owner antes de propagar: " +
			strings.Join(findings, " | ")}
}

func ownerLabel(res deploy.SharedResource) string {
	if res.Owner != "" {
		return res.Owner
	}
	return "plataforma"
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// renderDeclared imprime os pares serviço→valor de forma determinística.
func renderDeclared(byValue map[string]string) string {
	pairs := make([]string, 0, len(byValue))
	for v, svc := range byValue {
		pairs = append(pairs, fmt.Sprintf("%s=%q", svc, v))
	}
	sort.Strings(pairs)
	return strings.Join(pairs, " × ")
}
