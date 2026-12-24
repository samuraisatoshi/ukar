package dmapp_test

// report_service_test.go — unit tests for ReportService.
//
// Fakes in this file are prefixed "report" to avoid collision with fakes
// declared in service_test.go, query_service_test.go, etc. (same package
// dmapp_test). Helper makeEntity / makeRelation are reused from service_test.go.

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// report-prefixed fakes
// ---------------------------------------------------------------------------

// reportEntityStore is an in-memory EntityReader.
type reportEntityStore struct {
	entities []domainmap.CodeEntity
}

func (s *reportEntityStore) List(_ context.Context, ws string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0)
	for _, e := range s.entities {
		if e.WorkspaceID == ws {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *reportEntityStore) ListByFile(_ context.Context, ws, file string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0)
	for _, e := range s.entities {
		if e.WorkspaceID == ws && e.File == file {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *reportEntityStore) Get(_ context.Context, fqn, ws string) (domainmap.CodeEntity, error) {
	for _, e := range s.entities {
		if e.FQN == fqn && e.WorkspaceID == ws {
			return e, nil
		}
	}
	return domainmap.CodeEntity{}, domainmap.ErrNotFound
}

// reportRelationStore is an in-memory RelationReader.
type reportRelationStore struct {
	relations []domainmap.Relation
}

func (s *reportRelationStore) List(_ context.Context, ws string) ([]domainmap.Relation, error) {
	out := make([]domainmap.Relation, 0)
	for _, r := range s.relations {
		if r.WorkspaceID == ws {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *reportRelationStore) Get(_ context.Context, from, to string, kind domainmap.RelationKind) (domainmap.Relation, error) {
	for _, r := range s.relations {
		if r.From == from && r.To == to && r.Kind == kind {
			return r, nil
		}
	}
	return domainmap.Relation{}, domainmap.ErrNotFound
}

// reportSnapshotStore is an in-memory SnapshotRepo; List returns DESC by CreatedAt.
type reportSnapshotStore struct {
	snaps []domainmap.Snapshot
}

func (s *reportSnapshotStore) List(_ context.Context, ws string) ([]domainmap.Snapshot, error) {
	out := make([]domainmap.Snapshot, 0)
	for _, snap := range s.snaps {
		if snap.WorkspaceID == ws {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (s *reportSnapshotStore) Get(_ context.Context, id, ws string) (domainmap.Snapshot, error) {
	for _, snap := range s.snaps {
		if snap.ID == id && snap.WorkspaceID == ws {
			return snap, nil
		}
	}
	return domainmap.Snapshot{}, domainmap.ErrNotFound
}

func (s *reportSnapshotStore) Save(_ context.Context, snap domainmap.Snapshot) error {
	s.snaps = append(s.snaps, snap)
	return nil
}

func (s *reportSnapshotStore) Delete(_ context.Context, _, _ string) error { return nil }

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// reportMakeEntity builds a CodeEntity with explicit file, package, and workspace.
func reportMakeEntity(fqn string, kind domainmap.EntityKind, pkg, file, ws string) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, kind, fqn, pkg, file, 1, ws, "", nil)
	if err != nil {
		panic(err)
	}
	return e
}

// reportMakeSnap constructs a Snapshot with the given counts and timestamp.
func reportMakeSnap(id, ws string, entities, relations int, createdAt time.Time) domainmap.Snapshot {
	return domainmap.Snapshot{
		ID:            id,
		WorkspaceID:   ws,
		EntityCount:   entities,
		RelationCount: relations,
		CreatedAt:     createdAt,
	}
}

// reportMakeRelation builds a Relation tagged to ws.
func reportMakeRelation(from, to string, kind domainmap.RelationKind, ws string) domainmap.Relation {
	return domainmap.Relation{From: from, To: to, Kind: kind, Confidence: 1.0, WorkspaceID: ws}
}

// reportNewSvc is the standard service constructor for report tests.
func reportNewSvc(es *reportEntityStore, rs *reportRelationStore, ss *reportSnapshotStore) *dmapp.ReportService {
	return dmapp.NewReportService(es, rs, ss)
}

// ---------------------------------------------------------------------------
// Tests: SnapshotReport
// ---------------------------------------------------------------------------

// TestReport_SnapshotReport_ReturnsNewest verifies that the most recent snapshot
// is returned when multiple exist.
func TestReport_SnapshotReport_ReturnsNewest(t *testing.T) {
	now := time.Now()
	older := reportMakeSnap("old", "ws", 3, 1, now.Add(-time.Hour))
	newer := reportMakeSnap("new", "ws", 7, 2, now)

	ss := &reportSnapshotStore{snaps: []domainmap.Snapshot{older, newer}}
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, ss)

	got, err := svc.SnapshotReport(context.Background(), "ws")
	if err != nil {
		t.Fatalf("SnapshotReport: %v", err)
	}
	if got.ID != "new" {
		t.Errorf("want newest snapshot id=new, got %q", got.ID)
	}
}

// TestReport_SnapshotReport_ErrNotFound verifies ErrNotFound for an empty store.
func TestReport_SnapshotReport_ErrNotFound(t *testing.T) {
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, &reportSnapshotStore{})

	_, err := svc.SnapshotReport(context.Background(), "ws-empty")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Tests: BaselineReport
// ---------------------------------------------------------------------------

// TestReport_BaselineReport_Deltas verifies entity and relation deltas.
func TestReport_BaselineReport_Deltas(t *testing.T) {
	now := time.Now()
	baseline := reportMakeSnap("base", "ws", 5, 3, now.Add(-time.Hour))
	current := reportMakeSnap("curr", "ws", 8, 4, now)

	ss := &reportSnapshotStore{snaps: []domainmap.Snapshot{baseline, current}}
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, ss)

	diff, err := svc.BaselineReport(context.Background(), "ws", "base")
	if err != nil {
		t.Fatalf("BaselineReport: %v", err)
	}
	if diff.EntityDelta != 3 {
		t.Errorf("EntityDelta: want 3, got %d", diff.EntityDelta)
	}
	if diff.RelationDelta != 1 {
		t.Errorf("RelationDelta: want 1, got %d", diff.RelationDelta)
	}
	if diff.Baseline.ID != "base" {
		t.Errorf("Baseline.ID: want base, got %q", diff.Baseline.ID)
	}
	if diff.Current.ID != "curr" {
		t.Errorf("Current.ID: want curr, got %q", diff.Current.ID)
	}
}

// TestReport_BaselineReport_BaselineNotFound propagates ErrNotFound for a
// missing baseline snapshot.
func TestReport_BaselineReport_BaselineNotFound(t *testing.T) {
	now := time.Now()
	current := reportMakeSnap("curr", "ws", 5, 2, now)

	ss := &reportSnapshotStore{snaps: []domainmap.Snapshot{current}}
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, ss)

	_, err := svc.BaselineReport(context.Background(), "ws", "does-not-exist")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Fatalf("want ErrNotFound for missing baseline, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Tests: CardContext
// ---------------------------------------------------------------------------

// TestReport_CardContext_FiltersByFile verifies that only entities in the given
// files are returned.
func TestReport_CardContext_FiltersByFile(t *testing.T) {
	ws := "ws-cc"
	entities := []domainmap.CodeEntity{
		reportMakeEntity("pkg.A", domainmap.EntityKindFunc, "pkg", "a.go", ws),
		reportMakeEntity("pkg.B", domainmap.EntityKindFunc, "pkg", "b.go", ws),
		reportMakeEntity("pkg.C", domainmap.EntityKindFunc, "pkg", "c.go", ws),
	}
	es := &reportEntityStore{entities: entities}
	svc := reportNewSvc(es, &reportRelationStore{}, &reportSnapshotStore{})

	got, err := svc.CardContext(context.Background(), ws, []string{"a.go", "c.go"})
	if err != nil {
		t.Fatalf("CardContext: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 entities, got %d: %v", len(got), got)
	}
	fqns := map[string]bool{"pkg.A": false, "pkg.C": false}
	for _, e := range got {
		if _, ok := fqns[e.FQN]; !ok {
			t.Errorf("unexpected entity %q", e.FQN)
		}
		fqns[e.FQN] = true
	}
	for fqn, seen := range fqns {
		if !seen {
			t.Errorf("expected entity %q not found", fqn)
		}
	}
}

// TestReport_CardContext_Dedup verifies that duplicate FQNs are de-duplicated.
func TestReport_CardContext_Dedup(t *testing.T) {
	ws := "ws-dedup"
	// Same FQN "pkg.X" appearing twice in the store (edge case).
	e1 := reportMakeEntity("pkg.X", domainmap.EntityKindFunc, "pkg", "x.go", ws)
	e2 := e1 // identical FQN
	es := &reportEntityStore{entities: []domainmap.CodeEntity{e1, e2}}
	svc := reportNewSvc(es, &reportRelationStore{}, &reportSnapshotStore{})

	got, err := svc.CardContext(context.Background(), ws, []string{"x.go"})
	if err != nil {
		t.Fatalf("CardContext: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("want 1 deduped entity, got %d", len(got))
	}
}

// TestReport_CardContext_EmptyFilesReturnsEmpty verifies empty file list → empty result.
func TestReport_CardContext_EmptyFilesReturnsEmpty(t *testing.T) {
	ws := "ws-ef"
	es := &reportEntityStore{entities: []domainmap.CodeEntity{
		reportMakeEntity("pkg.A", domainmap.EntityKindFunc, "pkg", "a.go", ws),
	}}
	svc := reportNewSvc(es, &reportRelationStore{}, &reportSnapshotStore{})

	got, err := svc.CardContext(context.Background(), ws, nil)
	if err != nil {
		t.Fatalf("CardContext nil files: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("want empty result for nil files, got %d entities", len(got))
	}
}

// ---------------------------------------------------------------------------
// Tests: ContextBrief
// ---------------------------------------------------------------------------

// TestReport_ContextBrief_Aggregations verifies entity/relation counts and
// top-package ranking.
func TestReport_ContextBrief_Aggregations(t *testing.T) {
	ws := "ws-brief"
	entities := []domainmap.CodeEntity{
		// pkgA: 3 funcs
		reportMakeEntity("pkgA.F1", domainmap.EntityKindFunc, "pkgA", "a1.go", ws),
		reportMakeEntity("pkgA.F2", domainmap.EntityKindFunc, "pkgA", "a2.go", ws),
		reportMakeEntity("pkgA.F3", domainmap.EntityKindFunc, "pkgA", "a3.go", ws),
		// pkgB: 2 structs
		reportMakeEntity("pkgB.S1", domainmap.EntityKindStruct, "pkgB", "b1.go", ws),
		reportMakeEntity("pkgB.S2", domainmap.EntityKindStruct, "pkgB", "b2.go", ws),
		// pkgC: 1 interface
		reportMakeEntity("pkgC.I1", domainmap.EntityKindInterface, "pkgC", "c1.go", ws),
	}
	relations := []domainmap.Relation{
		reportMakeRelation("pkgA.F1", "pkgB.S1", domainmap.RelationKindCalls, ws),
		reportMakeRelation("pkgA.F2", "pkgB.S2", domainmap.RelationKindCalls, ws),
		reportMakeRelation("pkgB.S1", "pkgC.I1", domainmap.RelationKindImplements, ws),
	}

	es := &reportEntityStore{entities: entities}
	rs := &reportRelationStore{relations: relations}
	svc := reportNewSvc(es, rs, &reportSnapshotStore{})

	brief, err := svc.ContextBrief(context.Background(), ws)
	if err != nil {
		t.Fatalf("ContextBrief: %v", err)
	}

	// Total counts
	if brief.TotalEntities != 6 {
		t.Errorf("TotalEntities: want 6, got %d", brief.TotalEntities)
	}
	if brief.TotalRelations != 3 {
		t.Errorf("TotalRelations: want 3, got %d", brief.TotalRelations)
	}

	// Entity by kind
	if brief.EntityByKind[domainmap.EntityKindFunc] != 3 {
		t.Errorf("EntityByKind[func]: want 3, got %d", brief.EntityByKind[domainmap.EntityKindFunc])
	}
	if brief.EntityByKind[domainmap.EntityKindStruct] != 2 {
		t.Errorf("EntityByKind[struct]: want 2, got %d", brief.EntityByKind[domainmap.EntityKindStruct])
	}
	if brief.EntityByKind[domainmap.EntityKindInterface] != 1 {
		t.Errorf("EntityByKind[interface]: want 1, got %d", brief.EntityByKind[domainmap.EntityKindInterface])
	}

	// Relation by kind
	if brief.RelationByKind[domainmap.RelationKindCalls] != 2 {
		t.Errorf("RelationByKind[calls]: want 2, got %d", brief.RelationByKind[domainmap.RelationKindCalls])
	}
	if brief.RelationByKind[domainmap.RelationKindImplements] != 1 {
		t.Errorf("RelationByKind[implements]: want 1, got %d", brief.RelationByKind[domainmap.RelationKindImplements])
	}

	// Top packages: pkgA (3) > pkgB (2) > pkgC (1)
	if len(brief.TopPackages) < 3 {
		t.Fatalf("TopPackages: want at least 3, got %d", len(brief.TopPackages))
	}
	if brief.TopPackages[0].Package != "pkgA" || brief.TopPackages[0].Count != 3 {
		t.Errorf("TopPackages[0]: want pkgA:3, got %s:%d", brief.TopPackages[0].Package, brief.TopPackages[0].Count)
	}
	if brief.TopPackages[1].Package != "pkgB" || brief.TopPackages[1].Count != 2 {
		t.Errorf("TopPackages[1]: want pkgB:2, got %s:%d", brief.TopPackages[1].Package, brief.TopPackages[1].Count)
	}
}

// TestReport_ContextBrief_EmptyWorkspace returns zero counts with empty maps.
func TestReport_ContextBrief_EmptyWorkspace(t *testing.T) {
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, &reportSnapshotStore{})

	brief, err := svc.ContextBrief(context.Background(), "ws-empty")
	if err != nil {
		t.Fatalf("ContextBrief: %v", err)
	}
	if brief.TotalEntities != 0 || brief.TotalRelations != 0 {
		t.Errorf("want 0/0, got %d/%d", brief.TotalEntities, brief.TotalRelations)
	}
	if len(brief.TopPackages) != 0 {
		t.Errorf("want no top packages for empty workspace, got %d", len(brief.TopPackages))
	}
}

// ---------------------------------------------------------------------------
// Tests: Federate stub
// ---------------------------------------------------------------------------

// TestReport_Federate_ErrFederateNotSupported verifies the stub always returns
// domainmap.ErrFederateNotSupported.
func TestReport_Federate_ErrFederateNotSupported(t *testing.T) {
	svc := reportNewSvc(&reportEntityStore{}, &reportRelationStore{}, &reportSnapshotStore{})

	_, err := svc.Federate(context.Background(), "ws", domainmap.ExtractOptions{})
	if !errors.Is(err, domainmap.ErrFederateNotSupported) {
		t.Fatalf("want ErrFederateNotSupported, got %v", err)
	}
}
