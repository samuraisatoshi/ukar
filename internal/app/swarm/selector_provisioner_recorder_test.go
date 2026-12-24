package swarmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/provision"
)

type fakeRecorder struct {
	recorded  map[string]envregistry.EnvRecord
	forgotten []string
}

func newFakeRecorder() *fakeRecorder {
	return &fakeRecorder{recorded: map[string]envregistry.EnvRecord{}}
}

func (f *fakeRecorder) Record(rec envregistry.EnvRecord) { f.recorded[rec.EnvID] = rec }
func (f *fakeRecorder) Forget(id string)                 { f.forgotten = append(f.forgotten, id) }

func TestSelectorProvisioner_RecordsProvisionAndForgetsRelease(t *testing.T) {
	rec := newFakeRecorder()
	sp := NewSelectorProvisioner(stubSel{p: &stubProv{kind: provision.KindWorktree}})
	sp.SetRecorder(rec, "WS")

	if _, err := sp.Provision(context.Background(), "w1", "b"); err != nil {
		t.Fatalf("provision: %v", err)
	}
	got, ok := rec.recorded["w1"]
	if !ok {
		t.Fatal("provision must record a durable environment row")
	}
	if got.WorkspaceID != "WS" || got.OwnerKind != "swarm" || got.Owner != "w1" || got.Kind != envregistry.KindWorktree {
		t.Errorf("recorded row wrong: %+v", got)
	}

	if err := sp.Release(context.Background(), "w1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if len(rec.forgotten) != 1 || rec.forgotten[0] != "w1" {
		t.Errorf("release must forget the env, got %v", rec.forgotten)
	}
}

func TestSelectorProvisioner_NilRecorderNeverPanics(t *testing.T) {
	sp := NewSelectorProvisioner(stubSel{p: &stubProv{kind: provision.KindWorktree}})
	if _, err := sp.Provision(context.Background(), "w1", "b"); err != nil {
		t.Fatalf("provision without recorder must work: %v", err)
	}
	if err := sp.Release(context.Background(), "w1"); err != nil {
		t.Fatalf("release without recorder must work: %v", err)
	}
}
