package deploy

// shared_resource.go — CD-SHARED-RESOURCE-REGISTRY. Recurso de plataforma
// (Secret Manager, Parameter Manager, bucket, topic, Redis…) consumido por
// mais de um serviço.
//
// A definição é por DADO OBSERVADO, não por declaração humana: o modelo
// anterior exigia um manifest marcado platform-owned e, como ninguém marca
// nada, os checks nasceram inertes (zero manifests platform_owned no banco
// inteiro). Aqui, compartilhado é o que 2+ serviços de fato consomem.

import "sort"

// PlatformResourceTypes são os tipos que podem ser compartilhados. `service`
// fica de fora por construção: um serviço consome recursos, não é recurso de
// plataforma de outro serviço.
var PlatformResourceTypes = map[string]bool{
	"secret":            true,
	"config_param":      true,
	"bucket":            true,
	"pubsub_topic":      true,
	"redis":             true,
	"artifact_registry": true,
	"service_account":   true,
}

// SharedResource é a visão que o preflight tem de um recurso compartilhado.
// Tipo próprio do domínio de deploy (ISP): o grafo de infra é traduzido para
// cá pelo adapter, e nenhuma regra depende do formato do ICG.
type SharedResource struct {
	// Name é o nome do recurso (ex.: db-password, mo-d-infra-gcsBucket).
	Name string `json:"name"`
	// Type é o tipo de plataforma (secret, config_param, bucket…).
	Type string `json:"type"`
	// Owner é o workspace dono; vazio significa plataforma (orquestrador).
	Owner string `json:"owner,omitempty"`
	// Consumers são os serviços que consomem o recurso neste env.
	Consumers []string `json:"consumers,omitempty"`
	// Params são os parâmetros intrínsecos do recurso.
	Params map[string]string `json:"params,omitempty"`
	// Discovered indica que o recurso foi visto na cloud, não apenas
	// declarado por um manifest. Declarado-mas-não-descoberto é justamente
	// o caso do shared-resource-missing.
	Discovered bool `json:"discovered"`
}

// IsShared aplica a regra: tipo de plataforma consumido por 2+ serviços. Um
// recurso com um único consumer é privado daquele serviço — nenhum dos checks
// de compartilhamento se aplica a ele.
func (r SharedResource) IsShared() bool {
	return PlatformResourceTypes[r.Type] && len(r.Consumers) >= 2
}

// IsConsumedBy reporta se o serviço consome este recurso.
func (r SharedResource) IsConsumedBy(service string) bool {
	for _, c := range r.Consumers {
		if c == service {
			return true
		}
	}
	return false
}

// OwnedBy reporta se o workspace é o dono do recurso. Recurso sem dono
// declarado pertence à plataforma e nunca é "do" componente que o consome.
func (r SharedResource) OwnedBy(workspace string) bool {
	return r.Owner != "" && r.Owner == workspace
}

// SharedResourcesFor filtra os recursos compartilhados consumidos por um
// serviço, em ordem determinística.
func SharedResourcesFor(all []SharedResource, service string) []SharedResource {
	var out []SharedResource
	for _, r := range all {
		if r.IsShared() && r.IsConsumedBy(service) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// OtherConsumers devolve os consumers do recurso exceto o serviço dado.
func (r SharedResource) OtherConsumers(service string) []string {
	var out []string
	for _, c := range r.Consumers {
		if c != service {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}
