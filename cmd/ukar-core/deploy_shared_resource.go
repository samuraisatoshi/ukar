package main

import (
	"context"
	"encoding/json"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
)

// deploy_shared_resource.go — composition-root adapter for
// CD-SHARED-RESOURCE-REGISTRY: traduz o grafo de infra (ICG) para a visão que
// o preflight consome. Aqui NÃO mora regra — quem decide o que é compartilhado
// é o domínio (deploy.SharedResource.IsShared); este adapter só mapeia.
type sharedResourceAdapter struct {
	svc         *icgapp.Service
	workspaceID string
}

// entityMeta é o subconjunto do metadata da entidade que interessa ao
// preflight. Campos ausentes são o caso normal, não erro.
type entityMeta struct {
	OwnerWorkspaceID string            `json:"owner_workspace_id"`
	Source           string            `json:"source"`
	Discovered       *bool             `json:"discovered"`
	Params           map[string]string `json:"params"`
}

// SharedResources monta os recursos do env a partir das entidades e das
// arestas `uses` que chegam nelas. sessionID vazio: GraphView não deve gravar
// marcador de sessão só porque um preflight leu o grafo.
func (a sharedResourceAdapter) SharedResources(ctx context.Context, env deploy.Env) ([]deploy.SharedResource, error) {
	graph, err := a.svc.GraphView(ctx, a.workspaceID, "", string(env))
	if err != nil {
		return nil, err
	}

	byID := make(map[string]icg.Entity, len(graph.Entities))
	for _, e := range graph.Entities {
		byID[e.ID] = e
	}

	// consumers[recurso] = serviços que o consomem, via aresta `uses`.
	consumers := map[string][]string{}
	for _, edge := range graph.Edges {
		if edge.RelationType != icgUsesRelation {
			continue
		}
		from, ok := byID[edge.FromID]
		if !ok || from.TypeID != icgServiceType {
			continue // só serviço consome recurso de plataforma
		}
		consumers[edge.ToID] = append(consumers[edge.ToID], from.Name)
	}

	out := make([]deploy.SharedResource, 0, len(consumers))
	for _, e := range graph.Entities {
		if !deploy.PlatformResourceTypes[e.TypeID] {
			continue
		}
		meta := decodeEntityMeta(e.Metadata)
		out = append(out, deploy.SharedResource{
			Name:       e.Name,
			Type:       e.TypeID,
			Owner:      meta.OwnerWorkspaceID,
			Consumers:  consumers[e.ID],
			Params:     meta.Params,
			Discovered: meta.discovered(),
		})
	}
	return out, nil
}

const (
	icgUsesRelation = "uses"
	icgServiceType  = "service"
	// icgSourceManifest marca a entidade que veio da DERIVAÇÃO por manifest —
	// declarada, ainda não vista na cloud.
	icgSourceManifest = "manifest"
)

// discovered: a entidade conta como existente na cloud a menos que tenha vindo
// só da derivação por manifest. O default é `true` porque toda entidade que a
// descoberta cria (o caminho histórico do ICG) representa recurso real; marcar
// o contrário exigiria reescrever o que já está no grafo.
func (m entityMeta) discovered() bool {
	if m.Discovered != nil {
		return *m.Discovered
	}
	return m.Source != icgSourceManifest
}

func decodeEntityMeta(raw json.RawMessage) entityMeta {
	var m entityMeta
	if len(raw) == 0 {
		return m
	}
	_ = json.Unmarshal(raw, &m) // metadata livre: campo ausente é normal
	return m
}

var _ deployhttp.SharedResourceSource = sharedResourceAdapter{}
