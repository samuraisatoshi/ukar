package agentregistry

import (
	"testing"
	"time"
)

// CD-1164: alias resolution must be case-insensitive so BACK-END and back-end
// address the same agent.
func TestResolve_AliasCaseInsensitive(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour)
	r.Announce(RosterEntry{SessionID: "sess-1", Alias: "BACK-END"})

	id1, ok1 := r.Resolve("back-end") // lowercase query
	if !ok1 {
		t.Fatal("alias resolve must be case-insensitive (back-end -> BACK-END)")
	}
	id2, ok2 := r.Resolve("BACK-END") // exact
	if !ok2 || id1 != id2 {
		t.Fatalf("BACK-END and back-end must resolve to the same instance: %q/%v vs %q/%v", id1, ok1, id2, ok2)
	}
}

// CD-1164: alias conflict detection is case-insensitive.
func TestSetAlias_ConflictCaseInsensitive(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour)
	r.Announce(RosterEntry{SessionID: "s1"})
	r.Announce(RosterEntry{SessionID: "s2"})
	if _, err := r.SetAlias("s1", "Team"); err != nil {
		t.Fatalf("seed alias: %v", err)
	}
	if _, err := r.SetAlias("s2", "team"); err == nil {
		t.Error("alias conflict must be detected case-insensitively (team vs Team owned by s1)")
	}
}

