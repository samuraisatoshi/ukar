package kbhttp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

func mustWorker(t *testing.T, id string) swarm.WorkerID {
	t.Helper()
	w, err := swarm.NewWorkerID(id)
	if err != nil {
		t.Fatalf("NewWorkerID(%q): %v", id, err)
	}
	return w
}

// readSSEFrame reads one "data: ...\n\n" frame, returning the data payload.
func readSSEFrame(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	var data string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE frame: %v", err)
		}
		if line == "\n" { // blank line terminates the frame
			return data
		}
		if strings.HasPrefix(line, "data: ") {
			data = strings.TrimSuffix(strings.TrimPrefix(line, "data: "), "\n")
		}
	}
}

// AC2: the SSE endpoint emits each event as "data: {...}\n\n" and closes the
// stream when the client disconnects.
func TestSwarmEventsHandler_StreamsEventThenClosesOnDisconnect(t *testing.T) {
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()

	srv := httptest.NewServer(SwarmEventsHandler(emitter))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"?worker_id=w1", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	// Headers are written after Subscribe, so the subscription is now live.
	w1 := mustWorker(t, "w1")
	if err := emitter.Emit(context.Background(), swarm.SwarmEvent{
		ID: "ev-1", WorkerID: w1, At: 42, Kind: swarm.EventWorkerStarted,
		CardRef: swarm.NewCardRef("CD-110"),
	}); err != nil {
		t.Fatalf("emit: %v", err)
	}

	reader := bufio.NewReader(resp.Body)
	data := readSSEFrame(t, reader)

	var got sseEvent
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("unmarshal frame %q: %v", data, err)
	}
	if got.WorkerID != "w1" || got.Kind != string(swarm.EventWorkerStarted) || got.CardRef != "CD-110" {
		t.Fatalf("frame = %+v, want worker w1 / worker-started / CD-110", got)
	}

	// Disconnect: cancelling the request context must close the stream.
	cancel()
	done := make(chan error, 1)
	go func() {
		_, err := reader.ReadString('\n')
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected stream to close after client disconnect")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not close within 2s of disconnect")
	}
}

func TestSwarmEventsHandler_MissingWorkerIDIsBadRequest(t *testing.T) {
	emitter := swarm.NewInMemoryEmitter()
	defer emitter.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/swarm/events", nil)
	SwarmEventsHandler(emitter)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestSwarmSnapshotHandler_ReturnsProjectionJSON(t *testing.T) {
	p := swarmapp.NewSwarmProjection()
	w1 := mustWorker(t, "w1")
	if err := p.Apply(swarm.SwarmEvent{WorkerID: w1, Kind: swarm.EventWorkerStarted}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/swarm/snapshot", nil)
	SwarmSnapshotHandler(p)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var snap map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if snap["w1"] != string(swarm.StatusActive) {
		t.Fatalf("snapshot = %v, want w1=active", snap)
	}
}
