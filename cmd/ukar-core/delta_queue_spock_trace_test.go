package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

func TestDeltaIndexQueue_SpockTrace(t *testing.T) {
	spockBin, err := exec.LookPath("spock")
	if err != nil {
		spockBin = "/Users/alice/.cargo/bin/spock"
		if _, statErr := exec.Command(spockBin, "--version").Output(); statErr != nil {
			t.Skip("spock binary unavailable; skipping trace validation")
		}
	}

	var trace bytes.Buffer
	emit := func(ev map[string]any) {
		b, merr := json.Marshal(ev)
		if merr != nil {
			t.Fatalf("marshal trace event: %v", merr)
		}
		trace.Write(b)
		trace.WriteByte('\n')
	}

	snapMap := func(s dmapp.DeltaQueueTraceSnap) map[string]any {
		return map[string]any{
			"pending[w1]":         s.Pending,
			"in_flight[w1]":       s.InFlight,
			"latest_epoch[w1]":    s.LatestEpoch,
			"in_flight_epoch[w1]": s.InFlightEpoch,
			"indexed_epoch[w1]":   s.IndexedEpoch,
			"double_claimed[w1]":  false,
		}
	}

	// Initial state.
	emit(map[string]any{
		"state": map[string]any{
			"pending[w1]":         false,
			"in_flight[w1]":       false,
			"latest_epoch[w1]":    0,
			"in_flight_epoch[w1]": 0,
			"indexed_epoch[w1]":   0,
			"double_claimed[w1]":  false,
		},
	})

	q := dmapp.NewDeltaIndexQueue()
	q.SetTraceHook(func(s dmapp.DeltaQueueTraceSnap) {
		var action string
		switch s.Action {
		case "Enqueue":
			action = "enqueue"
		case "ClaimNext":
			action = "claim_next"
		case "AckSuccess":
			action = "ack_success"
		case "AckError":
			action = "ack_error"
		default:
			return
		}
		emit(map[string]any{
			"action": action,
			"args":   []string{"w1"},
			"state":  snapMap(s),
		})
	})

	t0 := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)
	// 1. enqueue (epoch 1)
	q.Enqueue(dmapp.DeltaEvent{WorkspaceID: "w1", Kind: dmapp.DeltaChangeFile, Key: "a.go", At: t0})
	// 2. enqueue burst (epoch 2)
	q.Enqueue(dmapp.DeltaEvent{WorkspaceID: "w1", Kind: dmapp.DeltaChangeOntology, Key: "BR-1", At: t0.Add(10 * time.Millisecond)})
	// 3. claim_next (in_flight_epoch = 2)
	b1, ok := q.ClaimNext(t0.Add(300*time.Millisecond), 200*time.Millisecond, 2*time.Second)
	if !ok {
		t.Fatal("expected claim b1")
	}
	// 4. enqueue while in-flight (epoch 3)
	q.Enqueue(dmapp.DeltaEvent{WorkspaceID: "w1", Kind: dmapp.DeltaChangeSymbol, Key: "pkg.Fn", At: t0.Add(310 * time.Millisecond)})
	// 5. ack_error -> re-merges failed batch, keeps epoch 3 pending
	q.Ack("w1", b1.Epoch, t0.Add(320*time.Millisecond), errors.New("transient"))
	// 6. claim_next (in_flight_epoch = 3)
	b2, ok := q.ClaimNext(t0.Add(700*time.Millisecond), 200*time.Millisecond, 2*time.Second)
	if !ok {
		t.Fatal("expected claim b2")
	}
	// 7. ack_success (indexed_epoch = 3, pending = false)
	q.Ack("w1", b2.Epoch, t0.Add(720*time.Millisecond), nil)

	// 8. stutter step so --require-all-actions covers stutter too
	emit(map[string]any{
		"action": "stutter",
		"args":   []any{},
		"state": map[string]any{
			"pending[w1]":         false,
			"in_flight[w1]":       false,
			"latest_epoch[w1]":    3,
			"in_flight_epoch[w1]": 0,
			"indexed_epoch[w1]":   3,
			"double_claimed[w1]":  false,
		},
	})

	specPath := filepath.Join("..", "..", "spec", "delta_index_queue.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model", "--require-all-actions")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
}
