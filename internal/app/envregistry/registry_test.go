package envregistry

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeStore struct {
	rows       map[string]EnvRecord
	upserts    int
	deletes    int
	failUpsert bool
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]EnvRecord{}} }

func (f *fakeStore) Upsert(_ context.Context, rec EnvRecord) error {
	if f.failUpsert {
		return errors.New("boom")
	}
	f.upserts++
	f.rows[rec.EnvID] = rec
	return nil
}

func (f *fakeStore) Delete(_ context.Context, id string) error {
	f.deletes++
	delete(f.rows, id)
	return nil
}

func (f *fakeStore) LoadAll(_ context.Context) ([]EnvRecord, error) {
	out := make([]EnvRecord, 0, len(f.rows))
	for _, r := range f.rows {
		out = append(out, r)
	}
	return out, nil
}

// at fixes the registry clock to t for deterministic age/state assertions.
func (r *Registry) at(t time.Time) { r.clock = func() time.Time { return t } }

func base() time.Time { return time.Date(2026, 7, 19, 12, 0, 0, 0, time.UTC) }

func TestRecordAndListWriteThrough(t *testing.T) {
	st := newFakeStore()
	r := New(st)
	r.at(base())
	r.Record(EnvRecord{EnvID: "e2", WorkspaceID: "WS", Kind: KindWorktree, Owner: "sess"})
	r.Record(EnvRecord{EnvID: "e1", WorkspaceID: "WS"})

	got := r.List(Filter{})
	if len(got) != 2 || got[0].EnvID != "e1" || got[1].EnvID != "e2" {
		t.Fatalf("expected sorted [e1 e2], got %+v", got)
	}
	if got[0].Kind != KindWorktree {
		t.Errorf("empty kind should default to worktree, got %q", got[0].Kind)
	}
	if got[0].State != StateActive {
		t.Errorf("fresh record should be active, got %q", got[0].State)
	}
	if st.upserts != 2 {
		t.Errorf("expected 2 write-through upserts, got %d", st.upserts)
	}
}

func TestListFiltersByKind(t *testing.T) {
	r := New(nil)
	r.at(base())
	r.Record(EnvRecord{EnvID: "wt1", Kind: KindWorktree})
	r.Record(EnvRecord{EnvID: "wt2", Kind: KindWorktree})
	r.Record(EnvRecord{EnvID: "tm1", Kind: KindSwarmTeammate, Path: "111,222"})

	got := r.List(Filter{Kind: KindSwarmTeammate})
	if len(got) != 1 || got[0].EnvID != "tm1" {
		t.Fatalf("expected only the swarm-teammate row, got %+v", got)
	}
	if got[0].Path != "111,222" {
		t.Errorf("expected Path to carry the PID CSV untouched, got %q", got[0].Path)
	}

	if all := r.List(Filter{}); len(all) != 3 {
		t.Fatalf("empty Kind filter should match everything, got %d rows", len(all))
	}
}

func TestRecordPreservesCreatedAt(t *testing.T) {
	r := New(nil)
	r.at(base())
	r.Record(EnvRecord{EnvID: "e1"})
	created := r.List(Filter{})[0].CreatedAt

	r.at(base().Add(time.Hour))
	r.Record(EnvRecord{EnvID: "e1"})
	got := r.List(Filter{})[0]
	if !got.CreatedAt.Equal(created) {
		t.Errorf("created_at must be preserved: was %v now %v", created, got.CreatedAt)
	}
	if !got.LastSeen.Equal(base().Add(time.Hour)) {
		t.Errorf("last_seen must advance, got %v", got.LastSeen)
	}
}

func TestForgetRemoves(t *testing.T) {
	st := newFakeStore()
	r := New(st)
	r.Record(EnvRecord{EnvID: "e1"})
	r.Forget("e1")
	if len(r.List(Filter{})) != 0 {
		t.Fatal("expected empty after forget")
	}
	if st.deletes != 1 {
		t.Errorf("expected 1 store delete, got %d", st.deletes)
	}
}

func TestTouchRefreshesLastSeen(t *testing.T) {
	r := New(nil)
	r.at(base())
	r.Record(EnvRecord{EnvID: "e1"})
	r.at(base().Add(time.Minute))
	r.Touch("e1")
	if !r.List(Filter{})[0].LastSeen.Equal(base().Add(time.Minute)) {
		t.Error("touch did not advance last_seen")
	}
}

func TestListFilters(t *testing.T) {
	r := New(nil)
	r.Record(EnvRecord{EnvID: "a", WorkspaceID: "W1", Owner: "s1"})
	r.Record(EnvRecord{EnvID: "b", WorkspaceID: "W2", Owner: "s2"})

	if got := r.List(Filter{WorkspaceID: "W1"}); len(got) != 1 || got[0].EnvID != "a" {
		t.Errorf("workspace filter failed: %+v", got)
	}
	if got := r.List(Filter{Owner: "s2"}); len(got) != 1 || got[0].EnvID != "b" {
		t.Errorf("owner filter failed: %+v", got)
	}
}

func TestEffectiveIdleFromAge(t *testing.T) {
	r := New(nil)
	r.idleAfter = 30 * time.Minute
	r.at(base())
	r.Record(EnvRecord{EnvID: "e1"})

	r.at(base().Add(time.Hour)) // > idleAfter since last_seen
	got := r.List(Filter{})[0]
	if got.State != StateIdle {
		t.Errorf("expected idle after age, got %q", got.State)
	}
	if len(r.List(Filter{State: StateIdle})) != 1 {
		t.Error("state filter should match derived idle")
	}
	// stored row is not mutated by the read.
	if r.envs["e1"].State != StateActive {
		t.Error("idle must be derived on read, not stored")
	}
}

func TestReconcileOrphanAndUntracked(t *testing.T) {
	st := newFakeStore()
	r := New(st)
	r.Record(EnvRecord{EnvID: "live"})
	r.Record(EnvRecord{EnvID: "gone"})

	untracked := r.Reconcile(map[string]bool{"live": true, "extra": true}, "")
	if len(untracked) != 1 || untracked[0] != "extra" {
		t.Errorf("expected untracked [extra], got %v", untracked)
	}
	if r.envs["gone"].State != StateOrphan {
		t.Errorf("missing runtime env must be orphan, got %q", r.envs["gone"].State)
	}
	if r.envs["live"].State != StateActive {
		t.Errorf("live env must stay active, got %q", r.envs["live"].State)
	}
}

func TestReconcileIsWorkspaceScoped(t *testing.T) {
	r := New(nil)
	r.Record(EnvRecord{EnvID: "w1e", WorkspaceID: "W1"})
	r.Record(EnvRecord{EnvID: "w2e", WorkspaceID: "W2"})

	// A probe covering only W1's repo must never orphan W2's rows.
	r.Reconcile(map[string]bool{"w1e": true}, "W1")
	if r.envs["w2e"].State != StateActive {
		t.Errorf("out-of-scope workspace row must not be orphaned, got %q", r.envs["w2e"].State)
	}
	r.Reconcile(map[string]bool{}, "W1")
	if r.envs["w1e"].State != StateOrphan {
		t.Errorf("in-scope missing env must be orphan, got %q", r.envs["w1e"].State)
	}
	if r.envs["w2e"].State != StateActive {
		t.Error("W2 row must remain untouched across W1 reconciles")
	}
}

func TestReconcileRestoresOnReappear(t *testing.T) {
	r := New(nil)
	r.Record(EnvRecord{EnvID: "e1"})
	r.Reconcile(map[string]bool{}, "")           // -> orphan
	r.Reconcile(map[string]bool{"e1": true}, "") // reappears
	if r.envs["e1"].State != StateActive {
		t.Errorf("reappeared env must be restored to active, got %q", r.envs["e1"].State)
	}
}

func TestReapByState(t *testing.T) {
	st := newFakeStore()
	r := New(st)
	r.Record(EnvRecord{EnvID: "keep"})
	r.Record(EnvRecord{EnvID: "orphan1"})
	r.Reconcile(map[string]bool{"keep": true}, "") // orphan1 -> orphan

	removed := r.Reap(ReapPolicy{States: []State{StateOrphan}})
	if len(removed) != 1 || removed[0] != "orphan1" {
		t.Errorf("expected reap [orphan1], got %v", removed)
	}
	if _, ok := r.envs["keep"]; !ok {
		t.Error("active env must survive orphan reap")
	}
}

func TestHydrateFromStore(t *testing.T) {
	st := newFakeStore()
	st.rows["e1"] = EnvRecord{EnvID: "e1", WorkspaceID: "WS", State: StateActive, LastSeen: base()}
	r := New(st)
	if err := r.Hydrate(context.Background()); err != nil {
		t.Fatalf("hydrate: %v", err)
	}
	if len(r.List(Filter{})) != 1 {
		t.Error("hydrate should populate the cache")
	}
}

func TestNilStoreNeverPanics(t *testing.T) {
	r := New(nil)
	r.Record(EnvRecord{EnvID: "e1"})
	r.Touch("e1")
	r.Forget("e1")
	if err := r.Hydrate(context.Background()); err != nil {
		t.Fatalf("nil-store hydrate must be a no-op, got %v", err)
	}
}

func TestPersistFailureDoesNotFailUpdate(t *testing.T) {
	st := newFakeStore()
	st.failUpsert = true
	r := New(st)
	r.Record(EnvRecord{EnvID: "e1"}) // upsert errors, logged, in-mem still holds
	if len(r.List(Filter{})) != 1 {
		t.Error("in-memory update must survive a store failure")
	}
}
