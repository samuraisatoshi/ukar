package agentregistry

import (
	"testing"
	"time"
)

// EP-120: a restart (new session_id -> new instance_id) with the SAME (workspace,
// alias) identity collapses onto one row instead of accumulating.
func TestAnnounce_RestartCollapsesByIdentity(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "run-1", WorkspaceID: "AGENTIC", Alias: "AGENTIC-BUILDER", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "run-2", WorkspaceID: "AGENTIC", Alias: "AGENTIC-BUILDER", Kind: KindFixed})

	list := r.List()
	if len(list) != 1 {
		t.Fatalf("restart must collapse to 1 identity, got %d", len(list))
	}
	if list[0].SessionID != "run-2" {
		t.Fatalf("identity must track the latest instance, got session %q", list[0].SessionID)
	}
	if list[0].InstanceID != string(InstanceIDForSession("run-2")) {
		t.Fatal("instance_id must be refreshed to the latest announcer")
	}
}

// EP-120: distinct aliases in the same workspace are distinct identities (spawn).
func TestAnnounce_MultipleAgentsPerWorkspace(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "human", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "spawn-a", WorkspaceID: "WS", Alias: "reviewer", Kind: KindSpawned})
	r.Announce(RosterEntry{SessionID: "spawn-b", WorkspaceID: "WS", Alias: "tester", Kind: KindSpawned})

	if got := len(r.List()); got != 3 {
		t.Fatalf("want 3 identities in WS, got %d", got)
	}
	residents := r.ListByWorkspace("ws", false) // casing-insensitive
	if len(residents) != 1 || residents[0].Alias != "WS-AGENT" {
		t.Fatalf("residents-only must yield the fixed agent, got %+v", residents)
	}
	all := r.ListByWorkspace("WS", true)
	if len(all) != 3 {
		t.Fatalf("include-spawned must yield all 3, got %d", len(all))
	}
}

// EP-120: a transient session upgrades to fixed once it gains a workspace, while an
// explicit spawned kind persists across bare heartbeats.
func TestAnnounce_KindUpgradeAndPersistence(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s"}) // no workspace -> transient
	if got := r.Announce(RosterEntry{SessionID: "s", WorkspaceID: "WS", Alias: "WS-AGENT"}); got.Kind != KindFixed {
		t.Fatalf("transient must upgrade to fixed on gaining a workspace, got %q", got.Kind)
	}
	r.Announce(RosterEntry{SessionID: "sp", WorkspaceID: "WS", Alias: "worker", Kind: KindSpawned})
	if got := r.Announce(RosterEntry{SessionID: "sp"}); got.Kind != KindSpawned { // bare heartbeat
		t.Fatalf("spawned kind must persist across bare heartbeat, got %q", got.Kind)
	}
}

// EP-120: a fixed identity persists in List (offline) past TTL; spawned/transient
// are reaped once expired.
func TestList_FixedPersistsOffline_EphemeralReaped(t *testing.T) {
	base := time.Now()
	r := NewSessionRoster(time.Hour)
	r.now = func() time.Time { return base }
	r.Announce(RosterEntry{SessionID: "res", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "spw", WorkspaceID: "WS", Alias: "worker", Kind: KindSpawned})

	r.now = func() time.Time { return base.Add(2 * time.Hour) } // past TTL
	list := r.List()
	if len(list) != 1 || list[0].Kind != KindFixed {
		t.Fatalf("only the fixed identity should survive offline, got %+v", list)
	}
	if list[0].Online {
		t.Fatal("expired fixed identity must be marked Online=false")
	}
}
