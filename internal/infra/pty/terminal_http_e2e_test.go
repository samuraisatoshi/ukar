package pty

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	terminalhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/terminal"
)

// End to end through real HTTP: the console starts a terminal, types, resizes, collapses (disconnects), types while
// away, reattaches from where it stopped, and closes. The real PTY manager and the real handlers; only the launched
// program is a plain shell instead of Claude Code.

// sseClient follows one terminal stream and accumulates the decoded output.
type sseClient struct {
	mu     sync.Mutex
	output strings.Builder
	lastID string
	events []string
	cancel context.CancelFunc
	done   chan struct{}
}

func connectStream(t *testing.T, baseURL, id, lastEventID string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/tools/terminal.session-stream?id="+id, nil)
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("stream connect: %v (status %v)", err, resp)
	}
	c := &sseClient{cancel: cancel, done: make(chan struct{})}
	t.Cleanup(cancel)
	go func() {
		defer close(c.done)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		var name, evID, data string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = line[len("event: "):]
			case strings.HasPrefix(line, "id: "):
				evID = line[len("id: "):]
			case strings.HasPrefix(line, "data: "):
				data = line[len("data: "):]
			case line == "" && name != "":
				c.apply(name, evID, data)
				name, evID, data = "", "", ""
			}
		}
	}()
	return c
}

func (c *sseClient) apply(name, id, data string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, name)
	if id != "" {
		c.lastID = id
	}
	if name == "replay" || name == "output" {
		var p struct {
			Data string `json:"data"`
		}
		if json.Unmarshal([]byte(data), &p) == nil {
			if raw, err := base64.StdEncoding.DecodeString(p.Data); err == nil {
				c.output.Write(raw)
			}
		}
	}
}

func (c *sseClient) snapshot() (output, lastID string, events []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.output.String(), c.lastID, append([]string(nil), c.events...)
}

func (c *sseClient) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if out, _, _ := c.snapshot(); strings.Contains(out, want) {
			return
		}
		if time.Now().After(deadline) {
			out, _, ev := c.snapshot()
			t.Fatalf("timed out waiting for %q; output so far %q, events %v", want, out, ev)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTerminalHTTP_EndToEnd(t *testing.T) {
	m := newTerminalTestManager(t)
	dir := t.TempDir()
	mux := http.NewServeMux()
	terminalhttp.NewHandlers(m, func(context.Context, string) (string, error) { return dir, nil }, "").Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	post := func(path, body string) map[string]any {
		t.Helper()
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s -> %d %v", path, resp.StatusCode, out)
		}
		return out
	}
	type_ := func(id, text string) {
		t.Helper()
		post("/tools/terminal.session-input", fmt.Sprintf(`{"id":%q,"data":%q}`, id, base64.StdEncoding.EncodeToString([]byte(text))))
	}

	// Start, then follow the output.
	started := post("/tools/terminal.session-start", `{"workspace_id":"WS","profile":"sh","rows":30,"cols":100}`)
	id, _ := started["id"].(string)
	if id == "" || started["running"] != true {
		t.Fatalf("start response = %v", started)
	}
	first := connectStream(t, srv.URL, id, "")

	// Type, and get the program's answer back.
	type_(id, "echo e2e-$((20+22))\n")
	first.waitFor(t, "e2e-42")

	// The size the console asked for is the size the program sees, and a resize reaches it while it runs.
	type_(id, "stty size\n")
	first.waitFor(t, "30 100")
	post("/tools/terminal.session-resize", fmt.Sprintf(`{"id":%q,"rows":40,"cols":120}`, id))
	type_(id, "stty size\n")
	first.waitFor(t, "40 120")

	// The dock is collapsed (or the page reloads): the stream goes away, the session lives on.
	out1, resumeFrom, _ := first.snapshot()
	if resumeFrom == "" {
		t.Fatalf("the stream never reported a resume offset (output %q)", out1)
	}
	first.cancel()
	<-first.done
	type_(id, "echo while-away-$((1+1))\n")

	// Reattaching from the last offset delivers what was missed, and only that.
	second := connectStream(t, srv.URL, id, resumeFrom)
	second.waitFor(t, "while-away-2")
	if out2, _, _ := second.snapshot(); strings.Contains(out2, "e2e-42") {
		t.Fatalf("reattach repeated output the client already had: %q", out2)
	}

	// The session is listed with its current size, and closing it ends the stream with an explicit end event.
	listed := post("/tools/terminal.session-list", `{"workspace_id":"WS"}`)
	sessions, _ := listed["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("list = %v, want the one open terminal", listed)
	}
	if s, _ := sessions[0].(map[string]any); s["rows"] != float64(40) || s["cols"] != float64(120) || s["running"] != true {
		t.Fatalf("listed session = %v, want 40x120 and running", s)
	}
	post("/tools/terminal.session-close", fmt.Sprintf(`{"id":%q}`, id))
	select {
	case <-second.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after the terminal was closed")
	}
	if _, _, ev := second.snapshot(); len(ev) == 0 || ev[len(ev)-1] != "end" {
		t.Fatalf("stream events = %v, want the last one to be end", ev)
	}
	after := post("/tools/terminal.session-list", `{"workspace_id":"WS"}`)
	if left, _ := after["sessions"].([]any); len(left) != 0 {
		t.Fatalf("after close the list = %v, want empty", after)
	}
}
