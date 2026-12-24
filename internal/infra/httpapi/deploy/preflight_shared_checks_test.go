package deployhttp

// preflight_shared_checks_test.go — CD-DEPLOY-SHARED-CHECKS (semântica) +
// CD-SHARED-RESOURCE-REGISTRY (fonte). Os 3 checks operam sobre o grafo de
// recursos compartilhados; o que eles enxergam vem do port, não de manifests
// marcados platform-owned — marcação que não existe em lugar nenhum e que
// recursos de plataforma não poderiam carregar.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type fakeSharedSource struct {
	resources []deploy.SharedResource
	err       error
}

func (f fakeSharedSource) SharedResources(context.Context, deploy.Env) ([]deploy.SharedResource, error) {
	return f.resources, f.err
}

// manifestsSvc devolve a lista inteira: os valores declarados pelos consumers
// vêm dos manifests, é isso que o conflito compara.
type manifestsSvc struct {
	DeployManifestSvc
	manifests []deploy.Manifest
	target    deploy.Manifest
}

func (f manifestsSvc) Get(context.Context, string, deploy.Env) (deploy.Manifest, error) {
	return f.target, nil
}
func (f manifestsSvc) List(context.Context, deploy.Env) ([]deploy.Manifest, error) {
	return f.manifests, nil
}
func (f manifestsSvc) Validate(context.Context, string, deploy.Env) ([]string, error) {
	return nil, nil
}

func svcManifest(service string, vars ...deploy.EnvVar) deploy.Manifest {
	return deploy.Manifest{Service: service, Env: deploy.Env("qa"), Image: "img:1", EnvVars: vars}
}

func sharedDeps(manifests []deploy.Manifest, target deploy.Manifest, src *fakeSharedSource) DeployDeps {
	deps := DeployDeps{Manifest: manifestsSvc{manifests: manifests, target: target}}
	if src != nil {
		deps.SharedResourceFactory = func(string) SharedResourceSource { return *src }
	}
	return deps
}

func runPreflightAs(t *testing.T, deps DeployDeps, workspace string) preflightResp {
	t.Helper()
	h := NewDeployHandlers(deps)
	body := `{"workspace_id":"ws","service":"api","env":"qa"}`
	r := httptest.NewRequest("POST", "/tools/deploy.preflight", strings.NewReader(body))
	if workspace != "" {
		r.Header.Set("X-Ukar-Workspace", workspace)
	}
	w := httptest.NewRecorder()
	h.handlePreflight(w, r)
	var resp preflightResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp
}

// bus é um recurso compartilhado padrão: 2 consumers, tipo de plataforma.
func bus(owner string, discovered bool, params map[string]string) deploy.SharedResource {
	return deploy.SharedResource{
		Name: "shared-bus", Type: "pubsub_topic", Owner: owner,
		Consumers: []string{"api", "portal"}, Params: params, Discovered: discovered,
	}
}

// discovered é um recurso qualquer do env com evidência de descoberta — sem
// pelo menos um, o check de ausência não tem base para afirmar nada.
func discovered() deploy.SharedResource {
	return deploy.SharedResource{
		Name: "outro-topic", Type: "pubsub_topic",
		Consumers: []string{"api", "portal"}, Discovered: true,
	}
}

func TestSharedResourceMissing_SkipsWhenDiscoveryNeverRan(t *testing.T) {
	// grafo populado só por derivação: nada foi visto na cloud ainda
	src := &fakeSharedSource{resources: []deploy.SharedResource{bus("acme-api", false, nil)}}
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), src), "BACK-END")

	c, ok := findCheck(resp.Checks, sharedMissingCheck)
	if !ok || c.Status != "skip" {
		t.Fatalf("%s = %+v, want skip — sem descoberta não se pode afirmar ausência", sharedMissingCheck, c)
	}
	if !strings.Contains(c.Detail, "icg.discover") {
		t.Errorf("detail deve dizer o que fazer: %q", c.Detail)
	}
	if !resp.OK {
		t.Errorf("falta de descoberta não pode bloquear deploy: %+v", resp.Checks)
	}
}

func TestSharedResourceMissing_BlocksComponentScope(t *testing.T) {
	src := &fakeSharedSource{resources: []deploy.SharedResource{bus("acme-api", false, nil), discovered()}}
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), src), "BACK-END")

	if resp.OK {
		t.Fatalf("recurso compartilhado ausente deve bloquear: %+v", resp.Checks)
	}
	c, ok := findCheck(resp.Checks, sharedMissingCheck)
	if !ok || c.Status != "fail" {
		t.Fatalf("%s = %+v, want fail", sharedMissingCheck, c)
	}
	for _, want := range []string{"shared-bus", "acme-api", "runbook de infra compartilhada"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("detail sem %q: %q", want, c.Detail)
		}
	}
}

func TestSharedResourceMissing_OwnerRunIsWillCreate(t *testing.T) {
	src := &fakeSharedSource{resources: []deploy.SharedResource{bus("acme-api", false, nil), discovered()}}
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), src), "acme-api")

	c, ok := findCheck(resp.Checks, sharedMissingCheck)
	if !ok || c.Status != "will-create" {
		t.Fatalf("%s = %+v, want will-create no run do próprio dono", sharedMissingCheck, c)
	}
	if !resp.OK {
		t.Errorf("will-create não pode bloquear: %+v", resp.Checks)
	}
}

func TestSharedResource_PlatformOwnedNeverBelongsToConsumer(t *testing.T) {
	// recurso sem dono declarado = plataforma; nenhum componente pode criá-lo
	src := &fakeSharedSource{resources: []deploy.SharedResource{bus("", false, nil), discovered()}}
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), src), "BACK-END")

	c, _ := findCheck(resp.Checks, sharedMissingCheck)
	if c.Status != "fail" || !strings.Contains(c.Detail, "plataforma") {
		t.Fatalf("%s = %+v, want fail apontando a plataforma como dona", sharedMissingCheck, c)
	}
}

func TestSharedResource_SingleConsumerIsNotShared(t *testing.T) {
	private := deploy.SharedResource{
		Name: "solo-bucket", Type: "bucket", Consumers: []string{"api"}, Discovered: false,
	}
	src := &fakeSharedSource{resources: []deploy.SharedResource{private, discovered()}}
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), src), "BACK-END")

	for _, name := range []string{sharedMissingCheck, intrinsicConflictCheck, sharedEvolutionCheck} {
		c, _ := findCheck(resp.Checks, name)
		if c.Status != "ok" {
			t.Errorf("recurso de um só consumer é privado; %s = %+v", name, c)
		}
	}
	if !resp.OK {
		t.Errorf("recurso privado não pode bloquear: %+v", resp.Checks)
	}
}

func TestIntrinsicParamConflict_NamesBothConsumers(t *testing.T) {
	src := &fakeSharedSource{resources: []deploy.SharedResource{
		bus("acme-api", true, map[string]string{"BUS_MAX_INFLIGHT": "100"}),
	}}
	manifests := []deploy.Manifest{
		svcManifest("api", deploy.EnvVar{Key: "BUS_MAX_INFLIGHT", Value: "100"}),
		svcManifest("portal", deploy.EnvVar{Key: "BUS_MAX_INFLIGHT", Value: "500"}),
	}
	resp := runPreflightAs(t, sharedDeps(manifests, manifests[0], src), "BACK-END")

	if resp.OK {
		t.Fatalf("conflito de parâmetro intrínseco deve bloquear: %+v", resp.Checks)
	}
	c, _ := findCheck(resp.Checks, intrinsicConflictCheck)
	if c.Status != "fail" {
		t.Fatalf("%s = %+v, want fail", intrinsicConflictCheck, c)
	}
	for _, want := range []string{"shared-bus.BUS_MAX_INFLIGHT", "api", "portal", "100", "500"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("detail sem %q: %q", want, c.Detail)
		}
	}
}

func TestIntrinsicParamConflict_SecretNeverCompared(t *testing.T) {
	src := &fakeSharedSource{resources: []deploy.SharedResource{
		bus("acme-api", true, map[string]string{"BUS_TOKEN": "bus-token:1"}),
	}}
	manifests := []deploy.Manifest{
		svcManifest("api", deploy.EnvVar{Key: "BUS_TOKEN", Value: "bus-token:1", Secret: true}),
		svcManifest("portal", deploy.EnvVar{Key: "BUS_TOKEN", Value: "bus-token:2", Secret: true}),
	}
	resp := runPreflightAs(t, sharedDeps(manifests, manifests[0], src), "BACK-END")

	c, _ := findCheck(resp.Checks, intrinsicConflictCheck)
	if c.Status != "ok" {
		t.Fatalf("secret não entra no conflito (vazaria a referência): %+v", c)
	}
	if strings.Contains(c.Detail, "bus-token") {
		t.Errorf("detail vazou referência de secret: %q", c.Detail)
	}
}

func TestSharedResourceEvolution_FindingDoesNotBlock(t *testing.T) {
	src := &fakeSharedSource{resources: []deploy.SharedResource{
		bus("acme-api", true, map[string]string{"BUS_ENDPOINT": "https://bus-v2"}),
	}}
	// evolução PURA: os consumers concordam entre si (nenhum conflito) e ambos
	// estão atrás do valor que o recurso passou a ter
	manifests := []deploy.Manifest{
		svcManifest("api", deploy.EnvVar{Key: "BUS_ENDPOINT", Value: "https://bus-v1"}),
		svcManifest("portal", deploy.EnvVar{Key: "BUS_ENDPOINT", Value: "https://bus-v1"}),
	}
	resp := runPreflightAs(t, sharedDeps(manifests, manifests[0], src), "BACK-END")

	if c, _ := findCheck(resp.Checks, intrinsicConflictCheck); c.Status != "ok" {
		t.Fatalf("consumers concordam entre si — não há conflito: %+v", c)
	}
	c, ok := findCheck(resp.Checks, sharedEvolutionCheck)
	if !ok || c.Status != "warn" {
		t.Fatalf("%s = %+v, want warn", sharedEvolutionCheck, c)
	}
	for _, want := range []string{"shared-bus.BUS_ENDPOINT", "2 consumer(s)", "api", "portal"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("detail sem %q: %q", want, c.Detail)
		}
	}
	if !resp.OK {
		t.Errorf("evolução é finding, não falha deste deploy: %+v", resp.Checks)
	}
}

func TestSharedChecks_NilFactorySkipsAndErrorFails(t *testing.T) {
	resp := runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), nil), "BACK-END")
	for _, name := range []string{sharedMissingCheck, intrinsicConflictCheck, sharedEvolutionCheck} {
		c, ok := findCheck(resp.Checks, name)
		if !ok || c.Status != "skip" {
			t.Errorf("%s = %+v, want skip sem grafo configurado", name, c)
		}
	}
	if !resp.OK {
		t.Errorf("skip não bloqueia: %+v", resp.Checks)
	}

	bad := &fakeSharedSource{err: errors.New("grafo indisponível")}
	resp = runPreflightAs(t, sharedDeps([]deploy.Manifest{svcManifest("api")}, svcManifest("api"), bad), "BACK-END")
	c, _ := findCheck(resp.Checks, sharedMissingCheck)
	if c.Status != "fail" || !strings.Contains(c.Detail, "grafo indisponível") {
		t.Errorf("erro de leitura do grafo é fail explícito: %+v", c)
	}
	if resp.OK {
		t.Error("erro de grafo deve bloquear — nunca um ok silencioso")
	}
}
