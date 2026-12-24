package oraclemiss

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeMissWriter struct {
	calls  chan Miss
	err    error
	panics bool
}

func newFakeMissWriter() *fakeMissWriter {
	return &fakeMissWriter{calls: make(chan Miss, 8)}
}

func (f *fakeMissWriter) SaveMiss(ctx context.Context, m Miss) error {
	if f.panics {
		panic("boom")
	}
	f.calls <- m
	return f.err
}

func awaitCall(t *testing.T, calls chan Miss) Miss {
	t.Helper()
	select {
	case m := <-calls:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background SaveMiss call")
		return Miss{}
	}
}

func assertNoCall(t *testing.T, calls chan Miss) {
	t.Helper()
	select {
	case m := <-calls:
		t.Fatalf("unexpected SaveMiss call: %+v", m)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestMissRecorder_RecordsBelowThreshold(t *testing.T) {
	w := newFakeMissWriter()
	r := NewMissRecorder(w, 0.45)

	r.RecordIfMiss("como acompanhar reindex do vault", 0.31, true, "UKAR")

	got := awaitCall(t, w.calls)
	if got.Query != "como acompanhar reindex do vault" || got.BestScore != 0.31 || got.WorkspaceID != "UKAR" {
		t.Errorf("got %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Error("CreatedAt not set")
	}
}

func TestMissRecorder_RecordsEmptyResultSet(t *testing.T) {
	w := newFakeMissWriter()
	r := NewMissRecorder(w, 0.45)

	r.RecordIfMiss("tool that does not exist", 0, false, "")

	got := awaitCall(t, w.calls)
	if got.Query != "tool that does not exist" || got.BestScore != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestMissRecorder_SkipsAboveThreshold(t *testing.T) {
	w := newFakeMissWriter()
	r := NewMissRecorder(w, 0.45)

	r.RecordIfMiss("oracle.reindex usage", 0.92, true, "")

	assertNoCall(t, w.calls)
}

func TestMissRecorder_DefaultThresholdAppliedWhenNonPositive(t *testing.T) {
	w := newFakeMissWriter()
	r := NewMissRecorder(w, 0)
	if r.threshold != DefaultThreshold {
		t.Errorf("threshold = %v, want default %v", r.threshold, DefaultThreshold)
	}

	// Just below the default (0.45) must still record.
	r.RecordIfMiss("q", 0.40, true, "")
	awaitCall(t, w.calls)
}

func TestMissRecorder_WriteFailureNeverPropagates(t *testing.T) {
	// Covers the AC: "falha de gravação nunca afeta a resposta da busca".
	// RecordIfMiss has no return value to inspect — the assertion is simply
	// that calling it with a failing writer does not panic or block the
	// caller, and the background call still happens (write attempted,
	// failure swallowed).
	w := newFakeMissWriter()
	w.err = errors.New("db unavailable")
	r := NewMissRecorder(w, 0.45)

	r.RecordIfMiss("q", 0.1, true, "")
	awaitCall(t, w.calls) // proves SaveMiss ran despite always erroring
}

func TestMissRecorder_WriterPanicNeverPropagates(t *testing.T) {
	w := newFakeMissWriter()
	w.panics = true
	r := NewMissRecorder(w, 0.45)

	// Must not crash the test process — the goroutine's recover() must catch it.
	r.RecordIfMiss("q", 0.1, true, "")
	time.Sleep(150 * time.Millisecond)
}

func TestMissRecorder_NilSafe(t *testing.T) {
	var r *MissRecorder
	r.RecordIfMiss("q", 0.1, true, "") // must not panic

	r2 := NewMissRecorder(nil, 0.45)
	r2.RecordIfMiss("q", 0.1, true, "") // nil writer must not panic
}

func TestMissRecorder_EmptyQueryIgnored(t *testing.T) {
	w := newFakeMissWriter()
	r := NewMissRecorder(w, 0.45)
	r.RecordIfMiss("", 0, false, "")
	assertNoCall(t, w.calls)
}
