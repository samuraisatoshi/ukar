package deployhttp

// authz_manifest_test.go — EP-117 W2: the authz decorator enforces owner-only
// writes (hard-block), platform-owned = orchestrator-only, legacy-unowned adoption,
// and owner/consumer/orchestrator read filtering.

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// mapManifestSvc is an in-memory DeployManifestSvc for decorator tests.
type mapManifestSvc struct {
	DeployManifestSvc
	store map[string]deploy.Manifest // key = service|env
}

func newMapSvc(seed ...deploy.Manifest) *mapManifestSvc {
	m := &mapManifestSvc{store: map[string]deploy.Manifest{}}
	for _, s := range seed {
		m.store[s.Service+"|"+string(s.Env)] = s
	}
	return m
}

func (m *mapManifestSvc) Get(_ context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	if v, ok := m.store[service+"|"+string(env)]; ok {
		return v, nil
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}
func (m *mapManifestSvc) List(_ context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	out := []deploy.Manifest{}
	for _, v := range m.store {
		if env == "" || v.Env == env {
			out = append(out, v)
		}
	}
	return out, nil
}
func (m *mapManifestSvc) Save(_ context.Context, man deploy.Manifest) error {
	m.store[man.Service+"|"+string(man.Env)] = man
	return nil
}
func (m *mapManifestSvc) AddEnvVar(_ context.Context, service string, env deploy.Env, _ deploy.EnvVar) (deploy.Manifest, error) {
	return m.store[service+"|"+string(env)], nil
}
func (m *mapManifestSvc) AddEnvVars(_ context.Context, service string, env deploy.Env, _ []deploy.EnvVar) (deploy.Manifest, error) {
	return m.store[service+"|"+string(env)], nil
}
func (m *mapManifestSvc) SetOwnership(_ context.Context, service string, env deploy.Env, own shared.Ownership) (deploy.Manifest, error) {
	key := service + "|" + string(env)
	man := m.store[key]
	man.Ownership = own
	m.store[key] = man
	return man, nil
}

type spyNotifier struct {
	fired     bool
	consumers []string
}

func (s *spyNotifier) NotifyConsumers(_ context.Context, consumers []string, _, _, _ string) {
	s.fired = true
	s.consumers = consumers
}

func TestAuthz_SetOwnership_NotifiesConsumers(t *testing.T) {
	inner := newMapSvc(owned("api", "dev", "COMP-A", false))
	sp := &spyNotifier{}
	a := newAuthzManifestSvc(inner, "COMP-A", "ORCH", sp)
	newOwn := shared.Ownership{OwnerWorkspaceID: "COMP-A", Consumers: []string{"COMP-B", "COMP-C"}}
	if _, err := a.SetOwnership(context.Background(), "api", "dev", newOwn); err != nil {
		t.Fatalf("owner SetOwnership: %v", err)
	}
	if !sp.fired || len(sp.consumers) != 2 {
		t.Fatalf("notifier must fire with consumers; got %+v", sp)
	}
	// non-owner cannot change ownership
	b := newAuthzManifestSvc(inner, "COMP-X", "ORCH", sp)
	if _, err := b.SetOwnership(context.Background(), "api", "dev", newOwn); !errors.Is(err, errForbidden) {
		t.Fatalf("non-owner SetOwnership must be forbidden; got %v", err)
	}
}

func owned(service, env, owner string, platform bool, consumers ...string) deploy.Manifest {
	return deploy.Manifest{Service: service, Env: deploy.Env(env),
		Ownership: shared.Ownership{OwnerWorkspaceID: owner, PlatformOwned: platform, Consumers: consumers}}
}

func TestAuthz_Write_OwnerOnly(t *testing.T) {
	inner := newMapSvc(owned("api", "dev", "COMP-A", false))
	// owner writes OK
	a := newAuthzManifestSvc(inner, "COMP-A", "ORCH", nil)
	if err := a.Save(context.Background(), owned("api", "dev", "COMP-A", false)); err != nil {
		t.Fatalf("owner save must succeed: %v", err)
	}
	// non-owner blocked
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil)
	if err := b.Save(context.Background(), owned("api", "dev", "COMP-A", false)); !errors.Is(err, errForbidden) {
		t.Fatalf("non-owner save must be forbidden, got %v", err)
	}
	// non-owner mutation blocked
	if _, err := b.AddEnvVar(context.Background(), "api", "dev", deploy.EnvVar{Key: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("non-owner mutation must be forbidden, got %v", err)
	}
}

func TestAuthz_Write_NewAdoptsRequestorAsOwner(t *testing.T) {
	inner := newMapSvc()
	a := newAuthzManifestSvc(inner, "COMP-A", "ORCH", nil)
	if err := a.Save(context.Background(), deploy.Manifest{Service: "new", Env: "dev"}); err != nil {
		t.Fatalf("new save must succeed: %v", err)
	}
	if got := inner.store["new|dev"].OwnerWorkspaceID; got != "COMP-A" {
		t.Fatalf("new manifest must adopt requestor as owner; got %q", got)
	}
}

func TestAuthz_Write_PlatformOwnedOrchestratorOnly(t *testing.T) {
	// component cannot create platform-owned config
	comp := newAuthzManifestSvc(newMapSvc(), "COMP-A", "ORCH", nil)
	if err := comp.Save(context.Background(), owned("shared", "dev", "", true)); !errors.Is(err, errForbidden) {
		t.Fatalf("component creating platform config must be forbidden, got %v", err)
	}
	// orchestrator can, and becomes owner
	inner := newMapSvc()
	orch := newAuthzManifestSvc(inner, "ORCH", "ORCH", nil)
	if err := orch.Save(context.Background(), owned("shared", "dev", "", true)); err != nil {
		t.Fatalf("orchestrator platform save must succeed: %v", err)
	}
	if got := inner.store["shared|dev"].OwnerWorkspaceID; got != "ORCH" {
		t.Fatalf("platform config owner must be orchestrator; got %q", got)
	}
}

func TestAuthz_Write_LegacyUnownedAdopted(t *testing.T) {
	inner := newMapSvc(owned("legacy", "dev", "", false)) // no owner
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil)
	if err := b.Save(context.Background(), deploy.Manifest{Service: "legacy", Env: "dev"}); err != nil {
		t.Fatalf("legacy unowned save must be adopted, got %v", err)
	}
	if got := inner.store["legacy|dev"].OwnerWorkspaceID; got != "COMP-B" {
		t.Fatalf("legacy manifest must be adopted by writer; got %q", got)
	}
}

func TestAuthz_Read_Filtering(t *testing.T) {
	inner := newMapSvc(
		owned("api", "dev", "COMP-A", false, "COMP-B"), // owner A, consumer B
		owned("web", "dev", "COMP-C", false),           // owner C only
		owned("shared", "dev", "ORCH", true),           // platform (orchestrator)
	)
	// component B: reads api (consumer) + shared (platform readable via orchestrator? no) ...
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil)
	if _, err := b.Get(context.Background(), "api", "dev"); err != nil {
		t.Fatalf("consumer B must read api: %v", err)
	}
	if _, err := b.Get(context.Background(), "web", "dev"); !errors.Is(err, errForbidden) {
		t.Fatalf("B must NOT read web (not owner/consumer), got %v", err)
	}
	if _, err := b.Get(context.Background(), "shared", "dev"); err != nil {
		t.Fatalf("B must read shared (platform-owned = common to all), got %v", err)
	}
	// orchestrator reads everything
	orch := newAuthzManifestSvc(inner, "ORCH", "ORCH", nil)
	list, err := orch.List(context.Background(), "dev")
	if err != nil || len(list) != 3 {
		t.Fatalf("orchestrator must read all 3; got %d err=%v", len(list), err)
	}
	// component B list is filtered to what it may read: api (consumer) + shared (platform)
	bl, _ := b.List(context.Background(), "dev")
	if len(bl) != 2 {
		t.Fatalf("B list must be filtered to api+shared (2); got %d: %+v", len(bl), bl)
	}
}
