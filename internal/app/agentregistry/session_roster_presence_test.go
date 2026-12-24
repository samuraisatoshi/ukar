package agentregistry

import (
	"context"
	"sync"
	"testing"
)

// fakePresenceStore is an in-memory PresenceStore for exercising the roster's
// write-through + hydrate paths without a live Postgres.
type fakePresenceStore struct {
	mu               sync.Mutex
	rows             map[string]RosterEntry
	upserts, deletes int
}

func newFakePresenceStore() *fakePresenceStore {
	return &fakePresenceStore{rows: map[string]RosterEntry{}}
}

func (f *fakePresenceStore) Upsert(_ context.Context, e RosterEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[e.InstanceID] = e
	f.upserts++
	return nil
}

func (f *fakePresenceStore) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, id)
	f.deletes++
	return nil
}

func (f *fakePresenceStore) LoadAll(_ context.Context) ([]RosterEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]RosterEntry, 0, len(f.rows))
	for _, e := range f.rows {
		out = append(out, e)
	}
	return out, nil
}

// AC1/AC3: Announce writes through to the durable store, carrying workspace_id.
func TestAnnounce_WritesThroughWithWorkspaceID(t *testing.T) {
	store := newFakePresenceStore()
	r := NewSessionRosterWithStore(0, store)

	got := r.Announce(RosterEntry{SessionID: "sess-back", WorkspaceID: "back-end", Cwd: "/p/back"})
	// EP-120: workspace_id is normalized (upper-cased) so casing variants dedupe.
	if got.WorkspaceID != "BACK-END" {
		t.Fatalf("entry workspace = %q, want BACK-END", got.WorkspaceID)
	}
	if store.upserts == 0 {
		t.Fatal("expected write-through upsert to store")
	}
	id := string(InstanceIDForSession("sess-back"))
	if store.rows[id].WorkspaceID != "BACK-END" {
		t.Fatalf("persisted workspace = %q, want BACK-END", store.rows[id].WorkspaceID)
	}
}

// A bare heartbeat (empty workspace_id) must preserve the previously stamped one.
func TestAnnounce_BareHeartbeatPreservesWorkspace(t *testing.T) {
	store := newFakePresenceStore()
	r := NewSessionRosterWithStore(0, store)
	r.Announce(RosterEntry{SessionID: "s", WorkspaceID: "orchestrator"})
	got := r.Announce(RosterEntry{SessionID: "s"}) // bare heartbeat
	if got.WorkspaceID != "ORCHESTRATOR" {
		t.Fatalf("workspace lost on bare heartbeat: %q", got.WorkspaceID)
	}
}

// AC3: List is cross-workspace (global) — different workspaces see each other.
func TestList_CrossWorkspaceGlobal(t *testing.T) {
	r := NewSessionRosterWithStore(0, newFakePresenceStore())
	r.Announce(RosterEntry{SessionID: "s-orch", WorkspaceID: "orchestrator"})
	r.Announce(RosterEntry{SessionID: "s-fe", WorkspaceID: "front-end"})
	if n := len(r.List()); n != 2 {
		t.Fatalf("List returned %d, want 2 (cross-workspace global)", n)
	}
}

// AC2: Deregister removes the durable row.
func TestDeregister_DeletesFromStore(t *testing.T) {
	store := newFakePresenceStore()
	r := NewSessionRosterWithStore(0, store)
	r.Announce(RosterEntry{SessionID: "s", WorkspaceID: "w"})
	r.Deregister("s")
	if store.deletes == 0 {
		t.Fatal("expected delete-through to store")
	}
	if _, ok := store.rows[string(InstanceIDForSession("s"))]; ok {
		t.Fatal("row not deleted from store")
	}
}

// AC2: Hydrate restores presence (and aliasCache) on a fresh roster — simulating an
// ukar-core restart where the UNLOGGED table survived.
func TestHydrate_RestoresPresenceAndAlias(t *testing.T) {
	store := newFakePresenceStore()
	// Seed the store as if a prior process had announced + aliased.
	warm := NewSessionRosterWithStore(0, store)
	warm.Announce(RosterEntry{SessionID: "sess-x", WorkspaceID: "back-end"})
	if _, err := warm.SetAlias("sess-x", "backend-api"); err != nil {
		t.Fatalf("set alias: %v", err)
	}

	// Fresh roster (new process) hydrates from the durable store.
	fresh := NewSessionRosterWithStore(0, store)
	if err := fresh.Hydrate(context.Background()); err != nil {
		t.Fatalf("hydrate: %v", err)
	}
	if n := len(fresh.List()); n != 1 {
		t.Fatalf("hydrated List = %d, want 1", n)
	}
	// Resolve by alias must work after hydrate (aliasCache rebuilt).
	if _, ok := fresh.Resolve("backend-api"); !ok {
		t.Fatal("resolve by alias failed after hydrate")
	}
	if _, ok := fresh.Resolve("sess-x"); !ok {
		t.Fatal("resolve by session_id failed after hydrate")
	}
}

// Nil store keeps the roster fully functional in-memory (backward compat).
func TestNilStore_InMemoryStillWorks(t *testing.T) {
	r := NewSessionRoster(0) // nil store
	r.Announce(RosterEntry{SessionID: "s", WorkspaceID: "w"})
	if _, ok := r.Resolve("s"); !ok {
		t.Fatal("in-memory resolve failed with nil store")
	}
	r.Deregister("s") // must not panic
}
