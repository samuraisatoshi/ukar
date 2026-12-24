package icgapp_test

// consumer_derivation_test.go — CD-SHARED-RESOURCE-REGISTRY: a derivação
// popula o grafo a partir do que os manifests já declaram, sem escrever em
// cloud e sem ler valor de secret.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// derivStore é um store in-memory que conhece os tipos usados pela derivação
// (o fake compartilhado devolve ErrTypeNotFound para qualquer tipo).
type derivStore struct {
	*fakeStore
}

func newDerivStore() *derivStore { return &derivStore{fakeStore: newFakeStore()} }

func (d *derivStore) GetEntityType(_ context.Context, id string) (icg.EntityType, error) {
	switch id {
	case icgapp.TypeService, icgapp.TypeFirebaseHostingSite, icgapp.TypeSecret, icgapp.TypeConfigParam:
		return icg.EntityType{ID: id, Label: id}, nil
	}
	return icg.EntityType{}, icg.ErrTypeNotFound
}

func (d *derivStore) GetRelationType(_ context.Context, id string) (icg.RelationType, error) {
	if id == icgapp.RelationUses {
		return icg.RelationType{
			ID:        id,
			FromTypes: []string{icgapp.TypeService, icgapp.TypeFirebaseHostingSite},
			ToTypes:   []string{icgapp.TypeSecret, icgapp.TypeConfigParam},
		}, nil
	}
	return icg.RelationType{}, icg.ErrRelationTypeNotFound
}

// UpsertEdge substitui por id — é o que garante a idempotência das arestas.
func (d *derivStore) UpsertEdge(_ context.Context, e icg.Edge) error {
	for i, existing := range d.edges {
		if existing.ID == e.ID {
			d.edges[i] = e
			return nil
		}
	}
	d.edges = append(d.edges, e)
	return nil
}

func (d *derivStore) ListEdgesByEnv(_ context.Context, _, _ string) ([]icg.Edge, error) {
	return d.edges, nil
}

type fakeConsumption struct {
	items []icgapp.ServiceConsumption
	err   error
}

func (f fakeConsumption) Consumptions(context.Context, string) ([]icgapp.ServiceConsumption, error) {
	return f.items, f.err
}

func newDerivation(store *derivStore, src icgapp.ConsumptionSource) *icgapp.ConsumerDerivationService {
	return icgapp.NewConsumerDerivationService(icgapp.NewService(store, nil), src)
}

func TestDerive_BuildsGraphFromManifests(t *testing.T) {
	store := newDerivStore()
	// o parâmetro só é ligado se JÁ existe no grafo (descoberto)
	store.addEntity(icg.Entity{
		ID: "dev:config_param:BUS_MAX_INFLIGHT", TypeID: icgapp.TypeConfigParam,
		Env: "dev", Name: "BUS_MAX_INFLIGHT",
	})
	src := fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "api", SecretRefs: []string{"db-password:latest", "jwt-secret:2"}, ParamKeys: []string{"BUS_MAX_INFLIGHT"}},
		{Service: "worker", SecretRefs: []string{"db-password:latest"}},
	}}
	rep, err := newDerivation(store, src).Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	if rep.Services != 2 {
		t.Errorf("services = %d, want 2", rep.Services)
	}
	// entidades criadas: 2 services + db-password + jwt-secret (o parâmetro já existia)
	if rep.Entities != 4 {
		t.Errorf("entities = %d, want 4", rep.Entities)
	}
	// arestas: api→db-password, api→jwt-secret, api→param, worker→db-password
	if rep.Edges != 4 {
		t.Errorf("edges = %d, want 4", rep.Edges)
	}
	if _, ok := store.entities["dev:secret:db-password"]; !ok {
		t.Errorf("entidade do secret não criada: %v", keysOf(store))
	}
	if _, ok := store.entities["dev:config_param:BUS_MAX_INFLIGHT"]; !ok {
		t.Errorf("entidade do parâmetro não criada: %v", keysOf(store))
	}
	// a versão da referência não entra no nome do secret
	if _, ok := store.entities["dev:secret:jwt-secret"]; !ok {
		t.Errorf("nome do secret deve ignorar a versão: %v", keysOf(store))
	}
	// o secret compartilhado tem 2 consumers — é o que torna o recurso shared
	var consumers int
	for _, e := range store.edges {
		if e.ToID == "dev:secret:db-password" && e.RelationType == icgapp.RelationUses {
			consumers++
		}
	}
	if consumers != 2 {
		t.Errorf("db-password deveria ter 2 consumers, tem %d", consumers)
	}
}

func TestDerive_IsIdempotent(t *testing.T) {
	store := newDerivStore()
	src := fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "api", SecretRefs: []string{"db-password:latest"}, ParamKeys: []string{"K"}},
	}}
	d := newDerivation(store, src)

	first, err := d.Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("1ª derivação: %v", err)
	}
	entitiesAfterFirst, edgesAfterFirst := len(store.entities), len(store.edges)

	second, err := d.Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("2ª derivação: %v", err)
	}
	if len(store.entities) != entitiesAfterFirst || len(store.edges) != edgesAfterFirst {
		t.Fatalf("grafo mudou na 2ª execução: entidades %d→%d, arestas %d→%d",
			entitiesAfterFirst, len(store.entities), edgesAfterFirst, len(store.edges))
	}
	if first.Entities == 0 || second.Entities != 0 {
		t.Errorf("2ª execução não pode criar entidade nova: 1ª=%d 2ª=%d", first.Entities, second.Entities)
	}
}

func TestDerive_MaskedRefIsFindingNotEntity(t *testing.T) {
	store := newDerivStore()
	src := fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "api", SecretRefs: []string{"***", "db-password:latest"}},
	}}
	rep, err := newDerivation(store, src).Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	if _, ok := store.entities["dev:secret:***"]; ok {
		t.Error("referência mascarada não pode virar entidade")
	}
	if len(rep.Findings) != 1 {
		t.Fatalf("findings = %v, want 1", rep.Findings)
	}
	if _, ok := store.entities["dev:secret:db-password"]; !ok {
		t.Error("a referência válida do mesmo serviço deve ser derivada")
	}
}

func TestDerive_PreservesDiscoveredEntity(t *testing.T) {
	store := newDerivStore()
	// entidade que a DESCOBERTA já criou — sem source=manifest
	store.addEntity(icg.Entity{
		ID: "dev:secret:db-password", TypeID: icgapp.TypeSecret, Env: "dev", Name: "db-password",
		Metadata: json.RawMessage(`{"discovered":true}`),
	})
	src := fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "api", SecretRefs: []string{"db-password:latest"}},
	}}
	if _, err := newDerivation(store, src).Derive(context.Background(), testWorkspaceID, "dev"); err != nil {
		t.Fatalf("Derive: %v", err)
	}
	got := string(store.entities["dev:secret:db-password"].Metadata)
	if got != `{"discovered":true}` {
		t.Errorf("derivação rebaixou entidade descoberta: metadata = %s", got)
	}
}

func TestDerive_ConfigKeyWithoutPlatformParamIsSkipped(t *testing.T) {
	store := newDerivStore()
	// GOOGLE_CLOUD_PROJECT existe no registry de config, mas NÃO é parâmetro
	// do Parameter Manager — nenhuma descoberta o criaria no grafo.
	src := fakeConsumption{items: []icgapp.ServiceConsumption{
		{Service: "api", ParamKeys: []string{"GOOGLE_CLOUD_PROJECT"}},
	}}
	rep, err := newDerivation(store, src).Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	if _, ok := store.entities["dev:config_param:GOOGLE_CLOUD_PROJECT"]; ok {
		t.Error("chave de config não pode virar parâmetro fantasma — nenhuma descoberta a confirmaria")
	}
	if rep.Edges != 0 {
		t.Errorf("sem parâmetro real não há aresta: %+v", rep)
	}
	if rep.Skipped != 1 {
		t.Errorf("skipped = %d, want 1", rep.Skipped)
	}
}

func TestDerive_NoSecretsNoEdges(t *testing.T) {
	store := newDerivStore()
	src := fakeConsumption{items: []icgapp.ServiceConsumption{{Service: "api"}}}
	rep, err := newDerivation(store, src).Derive(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("Derive: %v", err)
	}
	if rep.Edges != 0 {
		t.Errorf("serviço sem consumo não gera aresta: %+v", rep)
	}
}

func TestDerive_RejectsEmptyEnvAndPropagatesSourceError(t *testing.T) {
	store := newDerivStore()
	if _, err := newDerivation(store, fakeConsumption{}).Derive(context.Background(), testWorkspaceID, ""); err == nil {
		t.Error("env vazio deve ser erro")
	}
	boom := errors.New("registry fora do ar")
	if _, err := newDerivation(store, fakeConsumption{err: boom}).Derive(context.Background(), testWorkspaceID, "dev"); err == nil {
		t.Error("erro da fonte deve propagar, nunca virar grafo vazio silencioso")
	}
}

func keysOf(s *derivStore) []string {
	out := make([]string, 0, len(s.entities))
	for k := range s.entities {
		out = append(out, k)
	}
	return out
}
