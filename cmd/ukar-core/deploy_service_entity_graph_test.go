package main

// CD-DEPLOY-MANIFEST-RETIRE: the graph side of the retire. The fakes keep what they got, so each test
// reads the calls back: the workspace, the entity id, the reason, the actor and the cascade flag.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

const graphEntityID = "dev:service:core-api"

type memGraph struct {
	entities map[string]icg.Entity
	from, to map[string][]icg.Edge
	getErr   error
	fromErr  error
	toErr    error
	calls    []string
}

func (m *memGraph) GetEntity(_ context.Context, ws, id string) (icg.Entity, error) {
	m.calls = append(m.calls, "get "+ws+" "+id)
	if m.getErr != nil {
		return icg.Entity{}, m.getErr
	}
	e, ok := m.entities[ws+"|"+id]
	if !ok {
		return icg.Entity{}, icg.ErrEntityNotFound
	}
	return e, nil
}

func (m *memGraph) ListEdgesFrom(_ context.Context, ws, id string) ([]icg.Edge, error) {
	m.calls = append(m.calls, "from "+ws+" "+id)
	return m.from[id], m.fromErr
}

func (m *memGraph) ListEdgesTo(_ context.Context, ws, id string) ([]icg.Edge, error) {
	m.calls = append(m.calls, "to "+ws+" "+id)
	return m.to[id], m.toErr
}

type removeCall struct {
	workspace, id, reason, actor string
	cascade                      bool
}

type fakeRemover struct {
	readyErr error
	res      icgapp.RemovalResult
	err      error
	// byID and errByID answer for one entity id and win over res and err (a static site has two entities).
	byID    map[string]icgapp.RemovalResult
	errByID map[string]error
	calls   []removeCall
}

func (r *fakeRemover) CorrectionsReady() error { return r.readyErr }

func (r *fakeRemover) RemoveEntity(ctx context.Context, ws, id, reason string, cascade bool) (icgapp.RemovalResult, error) {
	r.calls = append(r.calls, removeCall{workspace: ws, id: id, reason: reason, actor: icgapp.ActorFromContext(ctx), cascade: cascade})
	if err, ok := r.errByID[id]; ok {
		return icgapp.RemovalResult{}, err
	}
	if res, ok := r.byID[id]; ok {
		return res, nil
	}
	return r.res, r.err
}

func newMemGraph() *memGraph {
	return &memGraph{
		entities: map[string]icg.Entity{"WS-1|" + graphEntityID: {ID: graphEntityID}},
		from:     map[string][]icg.Edge{graphEntityID: {{ID: "e2"}, {ID: "e1"}, {ID: "loop"}}},
		to:       map[string][]icg.Edge{graphEntityID: {{ID: "e3"}, {ID: "loop"}}},
	}
}

func graphWith(reader graphReader, rm *fakeRemover) *serviceEntityGraph {
	return &serviceEntityGraph{reader: reader, remover: func() entityRemover { return rm }}
}

func TestServiceEntityGraph_PreviewListsTheEntityAndEachEdgeOnce(t *testing.T) {
	mem := newMemGraph()
	got, err := graphWith(mem, &fakeRemover{}).PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := depapp.EntityPreview{EntityID: graphEntityID, Exists: true, EntityIDs: []string{graphEntityID}, EdgeIDs: []string{"e1", "e2", "e3", "loop"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
	wantCalls := []string{"get WS-1 " + graphEntityID, "from WS-1 " + graphEntityID, "to WS-1 " + graphEntityID}
	if !reflect.DeepEqual(mem.calls, wantCalls) {
		t.Fatalf("reads = %v, want %v", mem.calls, wantCalls)
	}
}

func TestServiceEntityGraph_PreviewOfAServiceWithNoEntity(t *testing.T) {
	mem := newMemGraph()
	got, err := graphWith(mem, &fakeRemover{}).PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvProd, "other-api", "")
	if err != nil {
		t.Fatalf("an absent entity is not an error: %v", err)
	}
	want := depapp.EntityPreview{EntityID: "prod:service:other-api"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview = %+v, want %+v", got, want)
	}
	if len(mem.calls) != 1 {
		t.Fatalf("an absent entity needs no edge read, calls = %v", mem.calls)
	}
}

func TestServiceEntityGraph_PreviewOfAnotherWorkspaceFindsNothing(t *testing.T) {
	got, err := graphWith(newMemGraph(), &fakeRemover{}).PreviewServiceEntity(context.Background(), "WS-OTHER", deploy.EnvDev, "core-api", "")
	if err != nil || got.Exists {
		t.Fatalf("the entity of another workspace must not be found: %+v, %v", got, err)
	}
}

func TestServiceEntityGraph_PreviewReadFailures(t *testing.T) {
	cause := errors.New("db down")
	tests := []struct {
		name string
		set  func(m *memGraph)
		want string
	}{
		{"entity", func(m *memGraph) { m.getErr = cause }, "read entity " + graphEntityID},
		{"edges from", func(m *memGraph) { m.fromErr = cause }, "list the edges from"},
		{"edges to", func(m *memGraph) { m.toErr = cause }, "list the edges to"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mem := newMemGraph()
			tc.set(mem)
			_, err := graphWith(mem, &fakeRemover{}).PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "")
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error with the cause and %q, got %v", tc.want, err)
			}
			if errors.Is(err, depapp.ErrRetireNotConfigured) {
				t.Fatal("a read failure is not a missing port")
			}
		})
	}
}

func TestServiceEntityGraph_RemoveCascadesWithTheReasonAndTheActor(t *testing.T) {
	rm := &fakeRemover{res: icgapp.RemovalResult{EntityID: graphEntityID, EdgesRemoved: []icgapp.EdgeRef{{ID: "e2"}, {ID: "e1"}, {ID: "e2"}}}}
	got, err := graphWith(newMemGraph(), rm).RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "stale since March", "sess-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := depapp.EntityRemoval{EntityID: graphEntityID, Removed: true, EntityIDs: []string{graphEntityID}, EdgeIDs: []string{"e1", "e2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("removal = %+v, want %+v", got, want)
	}
	wantCall := removeCall{workspace: "WS-1", id: graphEntityID, reason: "stale since March", actor: "sess-1", cascade: true}
	if len(rm.calls) != 1 || rm.calls[0] != wantCall {
		t.Fatalf("calls = %+v, want %+v", rm.calls, wantCall)
	}
}

func TestServiceEntityGraph_RemoveOfAMissingEntityIsNotAnError(t *testing.T) {
	rm := &fakeRemover{err: icg.ErrEntityNotFound}
	got, err := graphWith(newMemGraph(), rm).RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "stale", "s")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Removed || got.EntityID != graphEntityID || len(got.EdgeIDs) != 0 {
		t.Fatalf("removal = %+v, want removed false with the entity id", got)
	}
}

func TestServiceEntityGraph_RemoveFailureNamesTheEntityAndKeepsTheCause(t *testing.T) {
	cause := errors.New("constraint violation")
	_, err := graphWith(newMemGraph(), &fakeRemover{err: cause}).RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "stale", "s")
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), graphEntityID) {
		t.Fatalf("want an error with the cause and the entity id, got %v", err)
	}
}

func TestServiceEntityGraph_AGraphThatCannotRemoveStopsBothCalls(t *testing.T) {
	notReady := errors.New("audit trail not configured")
	rm := &fakeRemover{readyErr: notReady}
	mem := newMemGraph()
	g := graphWith(mem, rm)
	if _, err := g.PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", ""); !errors.Is(err, depapp.ErrRetireNotConfigured) || !strings.Contains(err.Error(), "audit trail") {
		t.Fatalf("preview: want ErrRetireNotConfigured that names the cause, got %v", err)
	}
	if _, err := g.RemoveServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "", "stale", "s"); !errors.Is(err, depapp.ErrRetireNotConfigured) {
		t.Fatalf("remove: want ErrRetireNotConfigured, got %v", err)
	}
	if len(mem.calls) != 0 || len(rm.calls) != 0 {
		t.Fatalf("a graph that cannot remove must not be read or changed: reads=%v removals=%v", mem.calls, rm.calls)
	}
}

func TestNewServiceEntityGraph(t *testing.T) {
	holder := &icgServiceHolder{}
	if g := newServiceEntityGraph(nil, holder); g != nil {
		t.Error("no reader must give a nil port")
	}
	if g := newServiceEntityGraph(newMemGraph(), nil); g != nil {
		t.Error("no holder must give a nil port")
	}

	g := newServiceEntityGraph(newMemGraph(), holder)
	if g == nil {
		t.Fatal("a reader and a holder must give a port")
	}
	_, err := g.PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "")
	if !errors.Is(err, depapp.ErrRetireNotConfigured) || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("a holder with no service: want ErrRetireNotConfigured that says not wired, got %v", err)
	}

	// The service arrives late, like the one of registerICG. A service with no correction store is not ready.
	holder.Set(icgapp.NewService(nil, nil))
	_, err = g.PreviewServiceEntity(context.Background(), "WS-1", deploy.EnvDev, "core-api", "")
	if !errors.Is(err, depapp.ErrRetireNotConfigured) || !strings.Contains(err.Error(), "correction store") {
		t.Fatalf("an unwired service: want ErrRetireNotConfigured that names the correction store, got %v", err)
	}
}

func TestManifestEntityIDs(t *testing.T) {
	tests := []struct {
		env      deploy.Env
		workload deploy.WorkloadType
		want     []string
	}{
		{deploy.EnvDev, "", []string{"dev:service:core-api"}},
		{deploy.EnvProd, deploy.WorkloadCloudRun, []string{"prod:service:core-api"}},
		{deploy.EnvDev, deploy.WorkloadGoBinary, []string{"dev:service:core-api"}},
		{deploy.EnvDev, deploy.WorkloadStaticSite, []string{"dev:firebase_hosting_site:core-api", "dev:service:core-api"}},
	}
	for _, tt := range tests {
		if got := manifestEntityIDs(tt.env, tt.workload, "core-api"); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("manifestEntityIDs(%s, %q) = %v, want %v", tt.env, tt.workload, got, tt.want)
		}
	}
}

func TestUniqueSorted(t *testing.T) {
	if got := uniqueSorted([]string{"b", "a", "b", "c", "a"}); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("got %v", got)
	}
	if got := uniqueSorted(nil); got == nil || len(got) != 0 {
		t.Errorf("nil must give an empty list, got %v", got)
	}
}
