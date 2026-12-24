package deployhttp

// CD-DEPLOY-DERIVE-STATIC-SITE: the workload type of a manifest decides its entity type, so the retire route and the
// audit entry of an account change pass it on, and the retire answer lists each entity.

import (
	"net/http"
	"reflect"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func staticSiteRig(t *testing.T) *rtRig {
	t.Helper()
	rig := newRtRig(t)
	site := rig.orig
	site.WorkloadType = deploy.WorkloadStaticSite
	rig.repo.data[saKey(site.Service, site.Env)] = site
	return rig
}

func TestRetireRoute_AStaticSiteReachesTheGraphWithItsWorkloadType(t *testing.T) {
	rig := staticSiteRig(t)
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", true), nil); w.Code != http.StatusOK {
		t.Fatalf("dry run: want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if rig.graph.workload != deploy.WorkloadStaticSite {
		t.Errorf("the dry run gave the graph the workload %q, want static-site", rig.graph.workload)
	}
	rig.graph.workload = ""
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil); w.Code != http.StatusOK {
		t.Fatalf("real call: want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if rig.graph.workload != deploy.WorkloadStaticSite {
		t.Errorf("the removal gave the graph the workload %q, want static-site", rig.graph.workload)
	}
	if len(rig.changes.got) != 1 || rig.changes.got[0].Workload != "static-site" {
		t.Errorf("audit entries = %+v, want the workload static-site", rig.changes.got)
	}
}

func TestRetireRoute_TheAnswerListsEachEntity(t *testing.T) {
	both := []string{"dev:firebase_hosting_site:core-api", "dev:service:core-api"}
	t.Run("two entities", func(t *testing.T) {
		rig := staticSiteRig(t)
		rig.graph.preview = depapp.EntityPreview{EntityID: both[0], Exists: true, EntityIDs: both, EdgeIDs: []string{"e1"}}
		for _, dry := range []bool{true, false} {
			w := retireCall(rig.h, rtBody("core-api", "dev", "stale", dry), nil)
			if w.Code != http.StatusOK {
				t.Fatalf("dry=%v: want 200, got %d (%s)", dry, w.Code, w.Body.String())
			}
			got := decodeRetire(t, w)
			if got["entity_id"] != both[0] || !reflect.DeepEqual(got["entity_ids"], []any{both[0], both[1]}) {
				t.Errorf("dry=%v: entity_id=%v entity_ids=%v, want %v", dry, got["entity_id"], got["entity_ids"], both)
			}
		}
	})
	t.Run("no entity gives an empty list, not null", func(t *testing.T) {
		rig := newRtRig(t)
		rig.graph.preview = depapp.EntityPreview{EntityID: both[1]}
		w := retireCall(rig.h, rtBody("core-api", "dev", "stale", true), nil)
		if got := decodeRetire(t, w); !reflect.DeepEqual(got["entity_ids"], []any{}) {
			t.Errorf("entity_ids = %#v, want an empty list", got["entity_ids"])
		}
	})
}

// The audit entry of an account change is written on the entity of the manifest, so it needs the workload type.
func TestPatchSA_TheAuditEntryCarriesTheWorkloadType(t *testing.T) {
	for _, tt := range []struct {
		workload deploy.WorkloadType
		want     string
	}{{deploy.WorkloadStaticSite, "static-site"}, {deploy.WorkloadCloudRun, "cloud-run"}, {"", ""}} {
		orig := saManifest(t, "old@p.iam")
		orig.WorkloadType = tt.workload
		log := &saLog{}
		h, _ := saHandler(t, orig, log)
		if w := patchSA(h, saBody("core-api", "set-sa", "new@p.iam", false), nil); w.Code != http.StatusOK {
			t.Fatalf("workload %q: want 200, got %d (%s)", tt.workload, w.Code, w.Body.String())
		}
		if len(log.got) != 1 || log.got[0].Workload != tt.want {
			t.Errorf("workload %q: audit entries = %+v, want the workload %q", tt.workload, log.got, tt.want)
		}
	}
}
