package depapp

// CD-DEPLOY-MANIFEST-RETIRE: ManifestService.Retire gives its own ports to the retirer.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func TestManifestService_RetireUsesThePortsOfTheService(t *testing.T) {
	rig := newRetireRig(t)
	svc := NewManifestService(ManifestPorts{Manifests: rig.repo, Archive: rig.archive, Graph: rig.graph, Changes: rig.changes}, fixedClock{})
	res, err := svc.Retire(context.Background(), rig.req())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rig.wantLog(t, "preview", "archive", "delete", "remove", "audit")
	if res.ArchiveID != "arc-1" || !res.EntityRemoved || !res.AuditRecorded {
		t.Fatalf("bad answer %+v", res)
	}
	if rig.stored("core-api") {
		t.Fatal("the manifest must be gone")
	}
}

func TestManifestService_RetireWithNoRetirePortsFailsClosed(t *testing.T) {
	rig := newRetireRig(t)
	svc := NewManifestService(ManifestPorts{Manifests: rig.repo}, fixedClock{})
	_, err := svc.Retire(context.Background(), rig.req())
	if !errors.Is(err, ErrRetireNotConfigured) {
		t.Fatalf("want ErrRetireNotConfigured, got %v", err)
	}
	rig.wantLog(t)
	if !rig.stored("core-api") {
		t.Fatal("a call that cannot run deleted the manifest")
	}
}

// Safe is the text for a caller: the step and what is left, never the cause.
func TestRetireError_SafeHoldsTheStepAndWhatIsLeftButNotTheCause(t *testing.T) {
	cause := errors.New("pq: connection refused at 10.0.0.5")
	tests := []struct {
		name string
		err  *RetireError
		want []string
	}{
		{"archive", &RetireError{Step: deploy.RetireStepArchive, Service: "core-api", Env: deploy.EnvDev, Err: cause},
			[]string{"retire core-api/dev stopped at step archive", "nothing was changed"}},
		{"delete", &RetireError{Step: deploy.RetireStepDeleteManifest, Service: "core-api", Env: deploy.EnvDev, ArchiveID: "arc-1", Err: cause},
			[]string{"step delete-manifest", "the manifest stays", "arc-1"}},
		{"remove entity", &RetireError{Step: deploy.RetireStepRemoveEntity, Service: "core-api", Env: deploy.EnvDev, ArchiveID: "arc-1", EntityID: "dev:service:core-api", Err: cause},
			[]string{"step remove-entity", "the manifest is gone", "arc-1", "dev:service:core-api", "icg_entity-delete"}},
		{"another step", &RetireError{Step: deploy.RetireStepAudit, Service: "core-api", Env: deploy.EnvDev, Err: cause},
			[]string{"retire core-api/dev stopped at step audit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			safe := tt.err.Safe()
			for _, want := range tt.want {
				if !strings.Contains(safe, want) {
					t.Errorf("Safe() = %q, want it to contain %q", safe, want)
				}
			}
			if strings.Contains(safe, "connection refused") || strings.Contains(safe, "10.0.0.5") {
				t.Errorf("Safe() holds the cause: %q", safe)
			}
			full := tt.err.Error()
			if !strings.Contains(full, safe) || !strings.Contains(full, "connection refused") {
				t.Errorf("Error() = %q, want the safe text and the cause", full)
			}
			if !errors.Is(tt.err, cause) {
				t.Error("the error must unwrap to its cause")
			}
		})
	}
}

// CD-DEPLOY-DERIVE-STATIC-SITE: the workload type of the manifest decides the entity type, so it reaches the
// graph port and the audit entry.
func TestRetire_TheWorkloadTypeOfTheManifestReachesTheGraphAndTheAudit(t *testing.T) {
	rig := newRetireRig(t)
	site := rig.orig
	site.WorkloadType = deploy.WorkloadStaticSite
	if err := rig.repo.fakeManifestRepo.SaveManifest(context.Background(), site); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rig.graph.previews) != 1 || rig.graph.previews[0].workload != deploy.WorkloadStaticSite {
		t.Errorf("preview calls = %+v, want the workload static-site", rig.graph.previews)
	}
	if len(rig.graph.removals) != 1 || rig.graph.removals[0].workload != deploy.WorkloadStaticSite {
		t.Errorf("removal calls = %+v, want the workload static-site", rig.graph.removals)
	}
	if len(rig.changes.recs) != 1 || rig.changes.recs[0].Workload != "static-site" {
		t.Errorf("audit entries = %+v, want the workload static-site", rig.changes.recs)
	}
}

// A static site may have two entities. The result lists each one, and the first is entity_id.
func TestRetire_TheResultListsEachEntityOfThePreviewAndOfTheRemoval(t *testing.T) {
	both := []string{"dev:firebase_hosting_site:core-api", "dev:service:core-api"}
	t.Run("a dry run lists what the call would remove", func(t *testing.T) {
		rig := newRetireRig(t)
		rig.graph.preview = EntityPreview{EntityID: both[0], Exists: true, EntityIDs: both, EdgeIDs: []string{"e1"}}
		req := rig.req()
		req.DryRun = true
		res, err := rig.retirer().Retire(context.Background(), req)
		if err != nil || res.EntityID != both[0] || !equalStrings(res.EntityIDs, both) {
			t.Fatalf("result = %+v (%v), want the entities %v", res, err, both)
		}
	})
	t.Run("a real call lists what it removed", func(t *testing.T) {
		rig := newRetireRig(t)
		rig.graph.removal = EntityRemoval{EntityID: both[0], Removed: true, EntityIDs: both, EdgeIDs: []string{"e1"}}
		res, err := rig.retirer().Retire(context.Background(), rig.req())
		if err != nil || res.EntityID != both[0] || !equalStrings(res.EntityIDs, both) || !res.EntityRemoved {
			t.Fatalf("result = %+v (%v), want the entities %v", res, err, both)
		}
	})
	t.Run("a manifest with no entity lists none", func(t *testing.T) {
		rig := newRetireRig(t)
		rig.graph.preview = EntityPreview{EntityID: both[0]}
		res, err := rig.retirer().Retire(context.Background(), rig.req())
		if err != nil || len(res.EntityIDs) != 0 || res.EntityRemoved {
			t.Fatalf("result = %+v (%v), want no entity", res, err)
		}
	})
}

func TestRetire_AStopAtTheGraphStepCarriesEachEntityThatMayBeLeft(t *testing.T) {
	both := []string{"dev:firebase_hosting_site:core-api", "dev:service:core-api"}
	rig := newRetireRig(t)
	rig.graph.preview = EntityPreview{EntityID: both[0], Exists: true, EntityIDs: both}
	rig.graph.removeErr = errors.New("constraint violation")
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	var stopped *RetireError
	if !errors.As(err, &stopped) || stopped.Step != deploy.RetireStepRemoveEntity || !equalStrings(stopped.EntityIDs, both) {
		t.Fatalf("err = %v, want a stop at remove-entity that carries %v", err, both)
	}
	for _, want := range []string{"the entities " + both[0] + ", " + both[1], "icg_entity-delete"} {
		if !strings.Contains(stopped.Safe(), want) {
			t.Errorf("Safe() = %q, want it to contain %q", stopped.Safe(), want)
		}
	}
}

func TestRetireError_SafeNamesTheOneEntityWhenThereIsOne(t *testing.T) {
	one := &RetireError{Step: deploy.RetireStepRemoveEntity, Service: "core-api", Env: deploy.EnvDev, ArchiveID: "arc-1", EntityID: "dev:service:core-api", EntityIDs: []string{"dev:service:core-api"}, Err: errors.New("x")}
	if got := one.Safe(); !strings.Contains(got, "so remove the entity dev:service:core-api with icg_entity-delete") {
		t.Errorf("Safe() = %q", got)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
