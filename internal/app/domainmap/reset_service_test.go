package dmapp_test

import (
	"context"
	"errors"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// resetEntityWriter records DeleteAll calls.
type resetEntityWriter struct {
	deletedAllWS []string
	saveErr      error
	deleteAllErr error
}

func (f *resetEntityWriter) Save(_ context.Context, _ domainmap.CodeEntity) error {
	return f.saveErr
}
func (f *resetEntityWriter) Delete(_ context.Context, _, _ string) error { return nil }
func (f *resetEntityWriter) DeleteAll(_ context.Context, ws string) error {
	if f.deleteAllErr != nil {
		return f.deleteAllErr
	}
	f.deletedAllWS = append(f.deletedAllWS, ws)
	return nil
}

// resetRelationWriter records DeleteAll calls.
type resetRelationWriter struct {
	deletedAllWS []string
}

func (f *resetRelationWriter) Save(_ context.Context, _ domainmap.Relation) error { return nil }
func (f *resetRelationWriter) Delete(_ context.Context, _, _ string, _ domainmap.RelationKind) error {
	return nil
}
func (f *resetRelationWriter) DeleteAll(_ context.Context, ws string) error {
	f.deletedAllWS = append(f.deletedAllWS, ws)
	return nil
}

func TestResetService_DeletesEntitiesAndRelations(t *testing.T) {
	ew := &resetEntityWriter{}
	rw := &resetRelationWriter{}
	svc := dmapp.NewResetService(ew, rw)

	if _, err := svc.Reset(context.Background(), "ws-reset"); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	if len(ew.deletedAllWS) != 1 || ew.deletedAllWS[0] != "ws-reset" {
		t.Errorf("EntityWriter.DeleteAll not called with ws-reset: %v", ew.deletedAllWS)
	}
	if len(rw.deletedAllWS) != 1 || rw.deletedAllWS[0] != "ws-reset" {
		t.Errorf("RelationWriter.DeleteAll not called with ws-reset: %v", rw.deletedAllWS)
	}
}

func TestResetService_Idempotent(t *testing.T) {
	ew := &resetEntityWriter{}
	rw := &resetRelationWriter{}
	svc := dmapp.NewResetService(ew, rw)

	// Reset twice — both calls must succeed.
	for i := 0; i < 2; i++ {
		if _, err := svc.Reset(context.Background(), "ws-idem"); err != nil {
			t.Fatalf("Reset call %d: %v", i+1, err)
		}
	}
	if len(ew.deletedAllWS) != 2 {
		t.Errorf("expected 2 DeleteAll calls on EntityWriter, got %d", len(ew.deletedAllWS))
	}
}

// afterRemovalPurger records how many entity deletions had happened when it ran.
type afterRemovalPurger struct {
	ew           *resetEntityWriter
	entitiesGone int
	err          error
}

func (p *afterRemovalPurger) PurgeGhostVectors(_ context.Context, ws string, apply bool) (domainmap.VectorPurgeReport, error) {
	p.entitiesGone = len(p.ew.deletedAllWS)
	return domainmap.VectorPurgeReport{WorkspaceID: ws, Applied: apply, EntityVectors: 4}, p.err
}

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md (Decisions 3).
func TestResetService_PurgesGhostVectorsAfterTheRemoval(t *testing.T) {
	ew, rw := &resetEntityWriter{}, &resetRelationWriter{}
	p := &afterRemovalPurger{ew: ew}
	svc := dmapp.NewResetService(ew, rw)
	svc.SetVectorPurger(p)

	report, err := svc.Reset(context.Background(), "ws-purge")
	if err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if p.entitiesGone != 1 {
		t.Errorf("the purge ran with %d entity deletions done, want it after the removal", p.entitiesGone)
	}
	if !report.Applied || report.EntityVectors != 4 || report.WorkspaceID != "ws-purge" {
		t.Errorf("report = %+v, want the applied purge report returned", report)
	}
}

func TestResetService_PurgeFailureIsReportedAfterTheRemoval(t *testing.T) {
	ew, rw := &resetEntityWriter{}, &resetRelationWriter{}
	svc := dmapp.NewResetService(ew, rw)
	svc.SetVectorPurger(&afterRemovalPurger{ew: ew, err: errors.New("db down")})

	_, err := svc.Reset(context.Background(), "ws-purge")
	if !errors.Is(err, domainmap.ErrVectorPurgeFailed) {
		t.Fatalf("err = %v, want ErrVectorPurgeFailed: a purge failure must not be hidden", err)
	}
	if len(ew.deletedAllWS) != 1 {
		t.Errorf("the entities were already removed (%d deletions) and stay removed", len(ew.deletedAllWS))
	}
}

func TestResetService_RemovalFailureSkipsThePurge(t *testing.T) {
	ew, rw := &resetEntityWriter{deleteAllErr: errors.New("db down")}, &resetRelationWriter{}
	p := &afterRemovalPurger{ew: ew}
	svc := dmapp.NewResetService(ew, rw)
	svc.SetVectorPurger(p)

	if _, err := svc.Reset(context.Background(), "ws-purge"); err == nil || errors.Is(err, domainmap.ErrVectorPurgeFailed) {
		t.Fatalf("err = %v, want the removal error", err)
	}
	if p.entitiesGone != 0 {
		t.Error("the purge must not run when the removal failed")
	}
}
