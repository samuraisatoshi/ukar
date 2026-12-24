package main

// CD-DEPLOY-MANIFEST-RETIRE: the wiring of the retire ports, and the effect of a retire on the derivation.

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type retireClock struct{}

func (retireClock) Now() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }

// memManifests is an in-memory manifest repo keyed by service and env.
type memManifests struct{ items map[string]deploy.Manifest }

func manifestKey(service string, env deploy.Env) string { return service + "|" + string(env) }

func (r *memManifests) GetManifest(_ context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	m, ok := r.items[manifestKey(service, env)]
	if !ok {
		return deploy.Manifest{}, deploy.ErrNotFound
	}
	return m, nil
}

func (r *memManifests) SaveManifest(_ context.Context, m deploy.Manifest) error {
	r.items[manifestKey(m.Service, m.Env)] = m
	return nil
}

func (r *memManifests) ListManifests(_ context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	out := []deploy.Manifest{}
	for _, m := range r.items {
		if env == "" || m.Env == env {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *memManifests) DeleteManifest(_ context.Context, service string, env deploy.Env) error {
	delete(r.items, manifestKey(service, env))
	return nil
}

type memArchive struct{ got []depapp.ArchiveRecord }

func (a *memArchive) ArchiveManifest(_ context.Context, rec depapp.ArchiveRecord) (string, error) {
	a.got = append(a.got, rec)
	return "archive-1", nil
}

func consumedServices(t *testing.T, src icgConsumptionSource) []string {
	t.Helper()
	got, err := src.Consumptions(context.Background(), "dev")
	if err != nil {
		t.Fatalf("consumptions: %v", err)
	}
	names := []string{}
	for _, c := range got {
		names = append(names, c.Service)
	}
	sort.Strings(names)
	return names
}

func TestRetire_AStaleManifestLeavesTheDerivationAndItsEntityGoes(t *testing.T) {
	repo := &memManifests{items: map[string]deploy.Manifest{}}
	for _, name := range []string{"core-api", "web"} {
		if err := repo.SaveManifest(context.Background(), deploy.Manifest{Service: name, Env: deploy.EnvDev,
			EnvVars: []deploy.EnvVar{{Key: "TOKEN", Value: "token-of-" + name, Secret: true}}}); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	archive, remover, events := &memArchive{}, &fakeRemover{}, &spyEventStore{}
	svc := depapp.NewManifestService(depapp.ManifestPorts{
		Manifests: repo, Archive: archive, Graph: graphWith(newMemGraph(), remover), Changes: newManifestChangeLog(events),
	}, retireClock{})
	src := icgConsumptionSource{manifests: svc}

	if got, want := consumedServices(t, src), []string{"core-api", "web"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("before the retire the derivation reads %v, want %v", got, want)
	}
	res, err := svc.Retire(context.Background(), depapp.RetireRequest{
		WorkspaceID: "WS-1", Service: "core-api", Env: deploy.EnvDev, Reason: "replaced by web", Actor: "sess-9",
	})
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if got, want := consumedServices(t, src), []string{"web"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the retire the derivation reads %v, want %v", got, want)
	}
	if !res.EntityRemoved || res.EntityID != graphEntityID || res.ArchiveID != "archive-1" || !res.AuditRecorded {
		t.Errorf("result = %+v", res)
	}
	wantRemove := []removeCall{{workspace: "WS-1", id: graphEntityID, reason: "replaced by web", actor: "sess-9", cascade: true}}
	if !reflect.DeepEqual(remover.calls, wantRemove) {
		t.Errorf("graph removals = %+v, want %+v", remover.calls, wantRemove)
	}
	if len(archive.got) != 1 || archive.got[0].Manifest.Service != "core-api" || archive.got[0].Reason != "replaced by web" {
		t.Errorf("archive = %+v", archive.got)
	}
	if len(events.got) != 1 || events.got[0].EntityID != graphEntityID || events.got[0].Reason != "manifest retire" {
		t.Errorf("audit events = %+v", events.got)
	}
}

func TestRetire_AManifestThatIsNotRetiredStaysInTheDerivation(t *testing.T) {
	repo := &memManifests{items: map[string]deploy.Manifest{}}
	_ = repo.SaveManifest(context.Background(), deploy.Manifest{Service: "core-api", Env: deploy.EnvDev})
	svc := depapp.NewManifestService(depapp.ManifestPorts{
		Manifests: repo, Archive: &memArchive{}, Graph: graphWith(newMemGraph(), &fakeRemover{}), Changes: newManifestChangeLog(&spyEventStore{}),
	}, retireClock{})
	res, err := svc.Retire(context.Background(), depapp.RetireRequest{
		WorkspaceID: "WS-1", Service: "core-api", Env: deploy.EnvDev, Reason: "check only", Actor: "sess-9", DryRun: true,
	})
	if err != nil || !res.DryRun {
		t.Fatalf("dry run: res=%+v err=%v", res, err)
	}
	if got := consumedServices(t, icgConsumptionSource{manifests: svc}); !reflect.DeepEqual(got, []string{"core-api"}) {
		t.Errorf("a dry run must change nothing, the derivation reads %v", got)
	}
}

func TestManifestPortsFor_NoStoreGivesNoRetirePortsAndTheRetireFailsClosed(t *testing.T) {
	ports := manifestPortsFor(coreDeps{}, "WS-1")
	if ports.Manifests == nil {
		t.Error("the manifest repo is always wired")
	}
	if ports.Archive != nil || ports.Graph != nil || ports.Changes != nil {
		t.Errorf("no store, so no port: archive=%v graph=%v changes=%v", ports.Archive, ports.Graph, ports.Changes)
	}
	_, err := depapp.NewManifestService(ports, retireClock{}).Retire(context.Background(), depapp.RetireRequest{
		WorkspaceID: "WS-1", Service: "core-api", Env: deploy.EnvDev, Reason: "x", Actor: "a", DryRun: true,
	})
	if !errors.Is(err, depapp.ErrRetireNotConfigured) {
		t.Errorf("err = %v, want ErrRetireNotConfigured", err)
	}
}

func TestManifestPortsFor_StoresGiveEveryPort(t *testing.T) {
	// The pool connects on first use, so this pool never opens a connection.
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	deps := coreDeps{
		pool: pool, icgStore: postgres.NewPgICGStore(pool), icgEventStore: postgres.NewPgICGEventsStore(pool),
		icgSvcRef: &icgServiceHolder{},
	}
	ports := manifestPortsFor(deps, "WS-1")
	if ports.Manifests == nil || ports.Archive == nil || ports.Graph == nil || ports.Changes == nil {
		t.Fatalf("every port must be wired: %+v", ports)
	}
	// The graph port reads the ICG service late: until registerICG sets it, the port says the graph is not wired.
	_, err = ports.Graph.RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "x", "a")
	if !errors.Is(err, depapp.ErrRetireNotConfigured) || !strings.Contains(err.Error(), "not wired") {
		t.Errorf("graph before registerICG: err = %v, want ErrRetireNotConfigured (not wired)", err)
	}
	// A service with no correction store still refuses, and the text names the real gap.
	deps.icgSvcRef.Set(icgapp.NewService(deps.icgStore, nil))
	_, err = ports.Graph.RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "x", "a")
	if !errors.Is(err, depapp.ErrRetireNotConfigured) || !strings.Contains(err.Error(), "correction store") {
		t.Errorf("graph after registerICG: err = %v, want ErrRetireNotConfigured (correction store)", err)
	}
}
