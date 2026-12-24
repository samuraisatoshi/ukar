package swarm

import (
	"strings"
	"testing"
)

func TestWorkerID(t *testing.T) {
	if _, err := NewWorkerID(""); err == nil {
		t.Fatal("expected error for empty WorkerID")
	}
	if _, err := NewWorkerID("   "); err == nil {
		t.Fatal("expected error for blank WorkerID")
	}
	w, err := NewWorkerID("worker-1")
	if err != nil || w.String() != "worker-1" {
		t.Fatalf("unexpected: %v %v", w, err)
	}
}

func TestWorkerActivityTruncation(t *testing.T) {
	long := strings.Repeat("x", 300)
	a := NewWorkerActivity(long, 1000)
	if len(a.Tail) != maxActivityTail {
		t.Fatalf("tail len %d, want %d", len(a.Tail), maxActivityTail)
	}
}

func TestApplySwarmEvent_ValidTransitions(t *testing.T) {
	wid, _ := NewWorkerID("w1")
	base := SwarmEvent{ID: "e1", WorkerID: wid, At: 1}

	cases := []struct {
		from   SwarmWorkerStatus
		kind   EventKind
		target SwarmWorkerStatus
	}{
		{StatusIdle, EventWorkerStarted, StatusActive},
		{StatusIdle, EventWorkerProgressed, StatusActive},
		{StatusActive, EventWorkerIdled, StatusIdle},
		{StatusActive, EventWorkerBlocked, StatusBlocked},
		{StatusActive, EventWorkerCompleted, StatusDone},
		{StatusActive, EventWorkerFailed, StatusError},
		{StatusBlocked, EventWorkerProgressed, StatusActive},
		{StatusBlocked, EventWorkerFailed, StatusError},
	}

	for _, c := range cases {
		ev := base
		ev.Kind = c.kind
		got, err := ApplySwarmEvent(c.from, ev)
		if err != nil {
			t.Errorf("%s +%s: unexpected error: %v", c.from, c.kind, err)
		}
		if got != c.target {
			t.Errorf("%s +%s: got %s, want %s", c.from, c.kind, got, c.target)
		}
	}
}

func TestApplySwarmEvent_InvalidTransitions(t *testing.T) {
	wid, _ := NewWorkerID("w1")
	base := SwarmEvent{ID: "e1", WorkerID: wid, At: 1}

	cases := []struct {
		from SwarmWorkerStatus
		kind EventKind
	}{
		{StatusIdle, EventWorkerIdled},
		{StatusIdle, EventWorkerBlocked},
		{StatusIdle, EventWorkerCompleted},
		{StatusIdle, EventWorkerFailed},
		{StatusBlocked, EventWorkerIdled},
		{StatusBlocked, EventWorkerCompleted},
	}

	for _, c := range cases {
		ev := base
		ev.Kind = c.kind
		_, err := ApplySwarmEvent(c.from, ev)
		if err == nil {
			t.Errorf("%s +%s: expected error but got nil", c.from, c.kind)
		}
	}
}

func TestApplySwarmEvent_TerminalStates(t *testing.T) {
	wid, _ := NewWorkerID("w1")
	kinds := []EventKind{
		EventWorkerStarted, EventWorkerProgressed, EventWorkerIdled,
		EventWorkerBlocked, EventWorkerCompleted, EventWorkerFailed,
	}
	for _, terminal := range []SwarmWorkerStatus{StatusDone, StatusError} {
		for _, k := range kinds {
			ev := SwarmEvent{ID: "e", WorkerID: wid, At: 1, Kind: k}
			_, err := ApplySwarmEvent(terminal, ev)
			if err == nil {
				t.Errorf("terminal %s +%s: expected error but got nil", terminal, k)
			}
		}
	}
}
