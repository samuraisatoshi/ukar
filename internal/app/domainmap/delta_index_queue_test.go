package dmapp

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDeltaIndexQueue_CoalesceConcurrentAndRetry(t *testing.T) {
	q := NewDeltaIndexQueue()
	t0 := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)

	// Burst of duplicate events coalesces into sorted sets.
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeFile, Key: "b.go", At: t0})
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeFile, Key: "a.go", At: t0.Add(10 * time.Millisecond)})
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeFile, Key: "a.go", At: t0.Add(20 * time.Millisecond)})
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeOntology, Key: "BR-01", At: t0.Add(30 * time.Millisecond)})

	// Before debounce elapses, ClaimNext returns false.
	if _, ok := q.ClaimNext(t0.Add(50*time.Millisecond), 200*time.Millisecond, 2*time.Second); ok {
		t.Fatal("should not claim before debounce elapses")
	}

	// Claim after debounce.
	b1, ok := q.ClaimNext(t0.Add(300*time.Millisecond), 200*time.Millisecond, 2*time.Second)
	if !ok {
		t.Fatal("expected ready batch")
	}
	if !reflect.DeepEqual(b1.Files, []string{"a.go", "b.go"}) || !reflect.DeepEqual(b1.OntologyIDs, []string{"BR-01"}) {
		t.Fatalf("unexpected coalesced batch: %+v", b1)
	}

	// Concurrent claim on same workspace is blocked while in-flight.
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeSymbol, Key: "pkg.NewFn", At: t0.Add(310 * time.Millisecond)})
	if _, ok := q.ClaimNext(t0.Add(600*time.Millisecond), 200*time.Millisecond, 2*time.Second); ok {
		t.Fatal("must not double-claim in-flight workspace")
	}

	// Ack failure re-merges failed keys without losing pkg.NewFn.
	q.Ack("ws-1", b1.Epoch, t0.Add(320*time.Millisecond), errors.New("transient"))
	b2, ok := q.ClaimNext(t0.Add(700*time.Millisecond), 200*time.Millisecond, 2*time.Second)
	if !ok {
		t.Fatal("expected retry batch after error")
	}
	if !reflect.DeepEqual(b2.Files, []string{"a.go", "b.go"}) || !reflect.DeepEqual(b2.Symbols, []string{"pkg.NewFn"}) {
		t.Fatalf("retry must preserve both failed and concurrent keys, got %+v", b2)
	}

	// Enqueue while b2 is in-flight, then AckSuccess must NOT clear it.
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeFile, Key: "c.go", At: t0.Add(710 * time.Millisecond)})
	q.Ack("ws-1", b2.Epoch, t0.Add(720*time.Millisecond), nil)

	st := q.Status("ws-1")
	if st.PendingFiles != 1 || st.InFlight || st.IndexedEpoch != b2.Epoch || st.ProcessedBatches != 1 || st.LastError != "" {
		t.Fatalf("unexpected status after concurrent enqueue + AckSuccess: %+v", st)
	}
	if st.LatestEpoch <= st.IndexedEpoch {
		t.Fatalf("expected LatestEpoch > IndexedEpoch, got %+v", st)
	}
}
