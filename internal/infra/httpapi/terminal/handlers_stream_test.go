package terminalhttp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
)

// The stream route: replay from an offset, live output with resume ids, and the three ways a stream ends.

// ---------------------------------------------------------------- stream

type sseEvent struct{ name, id, data string }

// openStream connects to the stream route of a real HTTP server and returns the events as they arrive.
func openStream(t *testing.T, h *Handlers, query string, hdr map[string]string) (events <-chan sseEvent, cancel func(), status int) {
	t.Helper()
	srv := httptest.NewServer(serve(h))
	t.Cleanup(srv.Close)
	ctx, cancelCtx := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/tools/terminal.session-stream"+query, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancelCtx()
		t.Fatalf("GET stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancelCtx()
		return nil, func() {}, resp.StatusCode
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q: terminal output must not be cached", cc)
	}
	ch := make(chan sseEvent, 64)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		var cur sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if cur.name != "" || cur.data != "" {
					ch <- cur
				}
				cur = sseEvent{}
			case strings.HasPrefix(line, ":"):
				ch <- sseEvent{name: "comment", data: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "event: "):
				cur.name = line[len("event: "):]
			case strings.HasPrefix(line, "id: "):
				cur.id = line[len("id: "):]
			case strings.HasPrefix(line, "data: "):
				cur.data = line[len("data: "):]
			}
		}
	}()
	return ch, cancelCtx, http.StatusOK
}

func nextEvent(t *testing.T, ch <-chan sseEvent) sseEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("the stream ended while an event was expected")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a stream event")
		return sseEvent{}
	}
}

type streamKit struct {
	live     chan domainpty.OutputChunk
	ended    chan struct{}
	detached atomic.Int32
	stream   *domainpty.TerminalStream
}

func newStreamKit(replay string, from int64, truncated bool) *streamKit {
	k := &streamKit{live: make(chan domainpty.OutputChunk, 8), ended: make(chan struct{})}
	k.stream = &domainpty.TerminalStream{Replay: []byte(replay), ReplayFrom: from, Truncated: truncated, Live: k.live, Ended: k.ended,
		Detach: func() { k.detached.Add(1) }}
	return k
}

func decodeData(t *testing.T, data string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("event data is not JSON: %q (%v)", data, err)
	}
	return m
}

func TestStream_SendsTheReplayThenTheLiveOutputWithResumeOffsets(t *testing.T) {
	kit := newStreamKit("hello", 0, false)
	port := &fakePort{stream: kit.stream}
	events, cancel, status := openStream(t, newHandlers(port, ""), "?id=sess-1", nil)
	defer cancel()
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}

	replay := nextEvent(t, events)
	if replay.name != "replay" || replay.id != "5" {
		t.Fatalf("first event = %+v, want replay with id 5 (the offset to resume from)", replay)
	}
	if d := decodeData(t, replay.data); d["from"] != float64(0) || d["truncated"] != false || d["data"] != b64("hello") {
		t.Fatalf("replay data = %v", d)
	}

	kit.live <- domainpty.OutputChunk{Offset: 5, Data: []byte(" world\x1b[0m")}
	out := nextEvent(t, events)
	if out.name != "output" || out.id != "15" {
		t.Fatalf("output event = %+v, want id 15", out)
	}
	if d := decodeData(t, out.data); d["offset"] != float64(5) || d["data"] != b64(" world\x1b[0m") {
		t.Fatalf("output data = %v", d)
	}

	close(kit.ended)
	close(kit.live)
	end := nextEvent(t, events)
	if end.name != "end" || decodeData(t, end.data)["reason"] != "exited" {
		t.Fatalf("closing event = %+v, want end/exited", end)
	}
}

func TestStream_ReplayThatLostOlderOutputSaysSo(t *testing.T) {
	kit := newStreamKit("tail", 900, true)
	events, cancel, _ := openStream(t, newHandlers(&fakePort{stream: kit.stream}, ""), "?id=sess-1&from=0", nil)
	defer cancel()
	replay := nextEvent(t, events)
	if d := decodeData(t, replay.data); d["truncated"] != true || d["from"] != float64(900) || replay.id != "904" {
		t.Fatalf("replay = %+v / %v", replay, d)
	}
}

// A client that reads too slowly is cut loose by the manager; the stream tells it where to reconnect from.
func TestStream_SlowClientIsToldWhereToResume(t *testing.T) {
	kit := newStreamKit("ab", 0, false)
	events, cancel, _ := openStream(t, newHandlers(&fakePort{stream: kit.stream}, ""), "?id=sess-1", nil)
	defer cancel()
	nextEvent(t, events) // replay, next offset 2
	kit.live <- domainpty.OutputChunk{Offset: 2, Data: []byte("cd")}
	nextEvent(t, events)
	close(kit.live) // Ended stays open: the client fell behind, the program did not exit
	ev := nextEvent(t, events)
	if ev.name != "lagged" || decodeData(t, ev.data)["next"] != float64(4) {
		t.Fatalf("event = %+v, want lagged with next 4", ev)
	}
}

func TestStream_ResumeOffsetComesFromTheQueryOrLastEventID(t *testing.T) {
	for _, c := range []struct {
		name, query string
		hdr         map[string]string
		want        int64
	}{
		{"query", "?id=sess-1&from=42", nil, 42},
		{"Last-Event-ID", "?id=sess-1", map[string]string{"Last-Event-ID": "77"}, 77},
		{"query wins over the header", "?id=sess-1&from=7", map[string]string{"Last-Event-ID": "77"}, 7},
		{"nothing means from the start", "?id=sess-1", nil, 0},
		{"negative is the start", "?id=sess-1&from=-5", nil, 0},
		{"garbage is the start", "?id=sess-1&from=abc", map[string]string{"Last-Event-ID": "x"}, 0},
	} {
		kit := newStreamKit("", 0, false)
		port := &fakePort{stream: kit.stream}
		events, cancel, _ := openStream(t, newHandlers(port, ""), c.query, c.hdr)
		nextEvent(t, events)
		cancel()
		port.mu.Lock()
		got := port.attachFrom
		port.mu.Unlock()
		if got != c.want {
			t.Errorf("%s: attached from %d, want %d", c.name, got, c.want)
		}
	}
}

func TestStream_DetachesWhenTheClientLeaves(t *testing.T) {
	kit := newStreamKit("x", 0, false)
	events, cancel, _ := openStream(t, newHandlers(&fakePort{stream: kit.stream}, ""), "?id=sess-1", nil)
	nextEvent(t, events)
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for kit.detached.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the attachment was not released after the client disconnected")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStream_KeepsTheConnectionAlive(t *testing.T) {
	kit := newStreamKit("", 0, false)
	events, cancel, _ := openStream(t, newHandlers(&fakePort{stream: kit.stream}, "").WithKeepAlive(20*time.Millisecond), "?id=sess-1", nil)
	defer cancel()
	nextEvent(t, events)
	if ev := nextEvent(t, events); ev.name != "comment" || ev.data != "ping" {
		t.Fatalf("expected a keep-alive comment, got %+v", ev)
	}
}

func TestStream_RefusesWhatItCannotServe(t *testing.T) {
	for _, c := range []struct {
		name, query string
		port        *fakePort
		token       string
		hdr         map[string]string
		want        int
	}{
		{"no id", "", &fakePort{}, "", nil, 400},
		{"unknown session", "?id=nope", &fakePort{attachErr: domainpty.ErrSessionNotFound}, "", nil, 404},
		{"token required and missing", "?id=sess-1", &fakePort{stream: newStreamKit("", 0, false).stream}, "s3cret", nil, 401},
		{"token in the query is not accepted", "?id=sess-1&token=s3cret", &fakePort{stream: newStreamKit("", 0, false).stream}, "s3cret", nil, 401},
	} {
		_, cancel, status := openStream(t, newHandlers(c.port, c.token), c.query, c.hdr)
		cancel()
		if status != c.want {
			t.Errorf("%s: status %d, want %d", c.name, status, c.want)
		}
	}

	kit := newStreamKit("", 0, false)
	events, cancel, status := openStream(t, newHandlers(&fakePort{stream: kit.stream}, "s3cret"), "?id=sess-1", map[string]string{"Authorization": "Bearer s3cret"})
	defer cancel()
	if status != http.StatusOK {
		t.Fatalf("with the token: status %d, want 200", status)
	}
	nextEvent(t, events)
}
