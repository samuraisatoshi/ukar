package agentregistry

import (
	"testing"
	"time"
)

// CD-1270: a custom alias (agent.iam) survives bare heartbeats that carry a
// fallback alias — the fallback applies only when the merged identity has none.
func TestAnnounceWithFallback_CustomAliasSurvivesHeartbeat(t *testing.T) {
	r := NewSessionRoster(0)
	r.AnnounceWithFallback(RosterEntry{SessionID: "s1", WorkspaceID: "BACK-END", Cwd: "/w"}, "BACK-END")
	if _, err := r.SetAlias("s1", "go-workers"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	// Heartbeat exactly like the a2a-receive.js hook: session_id + cwd only.
	got := r.AnnounceWithFallback(RosterEntry{SessionID: "s1", Cwd: "/w"}, "BACK-END")
	if got.Alias != "go-workers" {
		t.Fatalf("custom alias clobbered by heartbeat fallback: got %q", got.Alias)
	}
	if id, ok := r.Resolve("go-workers"); !ok || id != InstanceIDForSession("s1") {
		t.Fatalf("Resolve(go-workers) must return s1's instance, got %q ok=%v", id, ok)
	}
}

// CD-1270: the first announce of a session without alias still receives the
// workspace default.
func TestAnnounceWithFallback_FirstAnnounceGetsDefault(t *testing.T) {
	r := NewSessionRoster(0)
	got := r.AnnounceWithFallback(RosterEntry{SessionID: "s1", WorkspaceID: "BACK-END"}, "BACK-END")
	if got.Alias != "BACK-END" {
		t.Fatalf("first announce must receive the fallback alias, got %q", got.Alias)
	}
	if got.Kind != KindFixed {
		t.Fatalf("workspaced resident must be fixed, got %q", got.Kind)
	}
}

// CD-1271: two live sessions in the same workspace stay two distinct roster rows —
// the second never steals the resident's (workspace, alias) row via fallback.
func TestAnnounceWithFallback_TwoLiveSessionsSameWorkspaceStayDistinct(t *testing.T) {
	r := NewSessionRoster(0)
	a := r.AnnounceWithFallback(RosterEntry{SessionID: "sessA", WorkspaceID: "BACK-END"}, "BACK-END")
	b := r.AnnounceWithFallback(RosterEntry{SessionID: "sessB", WorkspaceID: "BACK-END"}, "BACK-END")

	if a.Alias != "BACK-END" {
		t.Fatalf("first session is the resident, got alias %q", a.Alias)
	}
	if b.Alias != "" {
		t.Fatalf("second live session must NOT claim the resident alias, got %q", b.Alias)
	}
	list := r.List()
	if len(list) != 2 {
		t.Fatalf("want 2 distinct rows for 2 live sessions, got %d: %+v", len(list), list)
	}

	// Heartbeat ping-pong must not collapse them either.
	r.AnnounceWithFallback(RosterEntry{SessionID: "sessA"}, "BACK-END")
	r.AnnounceWithFallback(RosterEntry{SessionID: "sessB"}, "BACK-END")
	if got := len(r.List()); got != 2 {
		t.Fatalf("heartbeats collapsed the rows: want 2, got %d", got)
	}
}

// CD-1271 anti-misrouting: Resolve(session) must always return that session's own
// instance, never another live session's — for both sessions of a workspace.
func TestResolve_NeverReturnsAnotherSessionsInstance(t *testing.T) {
	r := NewSessionRoster(0)
	r.AnnounceWithFallback(RosterEntry{SessionID: "sessA", WorkspaceID: "BACK-END"}, "BACK-END")
	r.AnnounceWithFallback(RosterEntry{SessionID: "sessB", WorkspaceID: "BACK-END"}, "BACK-END")
	if _, err := r.SetAlias("sessB", "semantic-data"); err != nil {
		t.Fatalf("SetAlias sessB: %v", err)
	}

	wantA, wantB := InstanceIDForSession("sessA"), InstanceIDForSession("sessB")
	if id, ok := r.Resolve("sessA"); !ok || id != wantA {
		t.Fatalf("Resolve(sessA)=%q ok=%v, want %q", id, ok, wantA)
	}
	if id, ok := r.Resolve("sessB"); !ok || id != wantB {
		t.Fatalf("Resolve(sessB)=%q ok=%v, want %q", id, ok, wantB)
	}
	if id, ok := r.Resolve("semantic-data"); !ok || id != wantB {
		t.Fatalf("Resolve(semantic-data)=%q ok=%v, want %q", id, ok, wantB)
	}
}

// CD-1271: an EXPIRED owner's row may be taken over (restart semantics), and the
// displaced owner's stale reverse indexes must be evicted so Resolve(old session)
// never yields the new owner's instance.
func TestAnnounceWithFallback_TakeoverOfExpiredRowEvictsStaleIndexes(t *testing.T) {
	base := time.Now()
	r := NewSessionRoster(time.Hour)
	r.now = func() time.Time { return base }
	r.AnnounceWithFallback(RosterEntry{SessionID: "old", WorkspaceID: "WS"}, "WS")

	r.now = func() time.Time { return base.Add(2 * time.Hour) } // old expired
	got := r.AnnounceWithFallback(RosterEntry{SessionID: "new", WorkspaceID: "WS"}, "WS")
	if got.Alias != "WS" {
		t.Fatalf("expired row must be claimable by the new session, got alias %q", got.Alias)
	}
	if id, ok := r.Resolve("old"); ok {
		t.Fatalf("Resolve(old) must miss after takeover, got %q", id)
	}
	if id, ok := r.Resolve("new"); !ok || id != InstanceIDForSession("new") {
		t.Fatalf("Resolve(new)=%q ok=%v, want new's own instance", id, ok)
	}
}

// EP-120 restart semantics preserved: an EXPLICIT same alias takes the row over,
// and the displaced session's indexes are cleaned (no misrouting window).
func TestAnnounce_ExplicitAliasTakeoverCleansIndexes(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "run-1", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "run-2", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: KindFixed})

	if got := len(r.List()); got != 1 {
		t.Fatalf("explicit-alias restart must collapse to 1 row, got %d", got)
	}
	if id, ok := r.Resolve("run-1"); ok {
		t.Fatalf("Resolve(run-1) must miss after takeover, got %q", id)
	}
	if id, ok := r.Resolve("run-2"); !ok || id != InstanceIDForSession("run-2") {
		t.Fatalf("Resolve(run-2)=%q ok=%v, want run-2's instance", id, ok)
	}
}

// CD-1271: SetAlias onto a key still occupied by an EXPIRED foreign session evicts
// the stale owner's indexes before overwriting.
func TestSetAlias_OverExpiredOwnerEvictsStaleIndexes(t *testing.T) {
	base := time.Now()
	r := NewSessionRoster(time.Hour)
	r.now = func() time.Time { return base }
	r.Announce(RosterEntry{SessionID: "old", WorkspaceID: "WS", Alias: "shared", Kind: KindFixed})

	r.now = func() time.Time { return base.Add(2 * time.Hour) } // old expired
	r.Announce(RosterEntry{SessionID: "new", WorkspaceID: "WS"})
	if _, err := r.SetAlias("new", "shared"); err != nil {
		t.Fatalf("SetAlias over expired owner must succeed, got %v", err)
	}
	if id, ok := r.Resolve("old"); ok {
		t.Fatalf("Resolve(old) must miss after alias takeover, got %q", id)
	}
	if id, ok := r.Resolve("shared"); !ok || id != InstanceIDForSession("new") {
		t.Fatalf("Resolve(shared)=%q ok=%v, want new's instance", id, ok)
	}
}
