package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// spyEventStore records the events that the adapter appends.
type spyEventStore struct {
	icg.EventStore
	got []icg.EntityEvent
	err error
}

func (s *spyEventStore) AppendEvent(_ context.Context, e icg.EntityEvent) (icg.EntityEvent, error) {
	s.got = append(s.got, e)
	return e, s.err
}

func TestIcgManifestChangeLog_WritesOneUpdateOnTheEntityOfTheService(t *testing.T) {
	spy := &spyEventStore{}
	log := newManifestChangeLog(spy)
	if log == nil {
		t.Fatal("a wired store must give a log")
	}
	err := log.RecordManifestChange(context.Background(), depapp.ManifestChange{
		WorkspaceID: "WS-1", Service: "core-api", Env: "dev", Op: "set-sa",
		Before: []byte(`{"service_accounts":["a"]}`), After: []byte(`{"service_accounts":["b"]}`), Actor: "sess-9",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spy.got) != 1 {
		t.Fatalf("events = %d, want 1", len(spy.got))
	}
	e := spy.got[0]
	if want := icgapp.EntityID("dev", icgapp.TypeService, "core-api"); e.EntityID != want {
		t.Errorf("entity id = %q, want %q", e.EntityID, want)
	}
	if !strings.HasPrefix(e.EntityID, "dev:") || !strings.HasSuffix(e.EntityID, "core-api") {
		t.Errorf("entity id %q must carry the env first and the service last", e.EntityID)
	}
	if e.WorkspaceID != "WS-1" || e.Op != icg.EventUpdated || e.Actor != "sess-9" || e.Reason != "manifest set-sa" {
		t.Errorf("event = %+v", e)
	}
	if string(e.Before) != `{"service_accounts":["a"]}` || string(e.After) != `{"service_accounts":["b"]}` {
		t.Errorf("before/after = %s / %s", e.Before, e.After)
	}
	if e.EdgeID != "" {
		t.Errorf("exactly one of the entity id and the edge id is set: edge=%q", e.EdgeID)
	}
}

func TestIcgManifestChangeLog_ReturnsTheStoreErrorWithContext(t *testing.T) {
	boom := errors.New("db down")
	log := newManifestChangeLog(&spyEventStore{err: boom})
	err := log.RecordManifestChange(context.Background(), depapp.ManifestChange{Service: "core-api", Env: "dev", Op: "remove-sa"})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want the store error", err)
	}
	if !strings.Contains(err.Error(), "remove-sa") || !strings.Contains(err.Error(), "core-api/dev") {
		t.Errorf("the error needs the op, the service and the env: %v", err)
	}
}

// A nil store must give a nil log: the handlers then refuse the change.
func TestNewManifestChangeLog_NilStoreGivesNilLog(t *testing.T) {
	if log := newManifestChangeLog(nil); log != nil {
		t.Fatalf("got %v, want nil", log)
	}
}

// CD-DEPLOY-DERIVE-STATIC-SITE: the entry goes on the entity that the type rule gives to the manifest.
func TestIcgManifestChangeLog_TheEntityFollowsTheWorkloadType(t *testing.T) {
	tests := []struct{ workload, want string }{
		{"static-site", "dev:firebase_hosting_site:client-portal"},
		{"cloud-run", "dev:service:client-portal"},
		{"go-binary", "dev:service:client-portal"},
		{"", "dev:service:client-portal"},
	}
	for _, tt := range tests {
		spy := &spyEventStore{}
		err := newManifestChangeLog(spy).RecordManifestChange(context.Background(), depapp.ManifestChange{
			WorkspaceID: "WS-1", Service: "client-portal", Env: "dev", Op: "retire", Workload: tt.workload,
		})
		if err != nil || len(spy.got) != 1 || spy.got[0].EntityID != tt.want {
			t.Errorf("workload %q: err=%v events=%+v, want the entity %s", tt.workload, err, spy.got, tt.want)
		}
	}
}
