package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// CD-SEC-LOOPBACK-API-HOST-ORIGIN-GUARD: replays the headers each in-repo caller really sent (testdata/caller_headers.json)
// against the guard (vault 11-Domain-Reference/Loopback-API-Guard.md).

//go:embed testdata/caller_headers.json
var recordedCallerHeaders []byte

type recordedCall struct {
	Caller  string            `json:"caller"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
}

type callerRecording struct {
	Calls []recordedCall `json:"calls"`
}

// recordingPort is the port of the recorder the headers were captured on; the replay maps it to the core's port.
const recordingPort = ":6594"

func loadRecordedCalls(t *testing.T) []recordedCall {
	t.Helper()
	var rec callerRecording
	if err := json.Unmarshal(recordedCallerHeaders, &rec); err != nil {
		t.Fatalf("testdata/caller_headers.json: %v", err)
	}
	if len(rec.Calls) == 0 {
		t.Fatal("testdata/caller_headers.json holds no calls")
	}
	return rec.Calls
}

func replayHeaders(c recordedCall) (host string, header map[string]string) {
	header = make(map[string]string, len(c.Headers))
	for k, v := range c.Headers {
		if strings.EqualFold(k, "host") {
			host = strings.Replace(v, recordingPort, ":6583", 1)
			continue
		}
		header[k] = v
	}
	return host, header
}

func TestRecordedCallers_CoverEveryInRepoClient(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range loadRecordedCalls(t) {
		seen[c.Caller] = true
	}
	for _, want := range []string{
		"node fetch (undici)",
		"node http.request",
		"node http.get",
		"ukar-mcp CoreClient.health",
		"ukar-mcp CoreClient.callTool",
		"ukar-mcp CoreClient.callToolGet",
		"ukar-mcp CoreClient on its default http://localhost host name",
		"hook lib ukar-workspace-resolver",
		"hook lib ukar-kanban-gate.checkGate",
		"ukar-cli (Go net/http)",
		"bun fetch (OpenCode plugin runtime)",
	} {
		if !seen[want] {
			t.Errorf("the recording has no request from %q", want)
		}
	}
}

func TestRecordedCallers_AreNotRefusedByTheGuard(t *testing.T) {
	reached := 0
	h := wrapEdge(countingHandler(&reached), "127.0.0.1:6583", quietLogger())

	want := 0
	for _, c := range loadRecordedCalls(t) {
		host, header := replayHeaders(c)
		if _, browser := header["origin"]; browser {
			t.Errorf("%s: the recording carries an Origin header, which only a browser sends", c.Caller)
		}
		if _, browser := header["sec-fetch-site"]; browser {
			t.Errorf("%s: the recording carries Sec-Fetch-Site, which only a browser sends", c.Caller)
		}
		// The recorded request itself, then the same headers on every kind of route.
		if got := serve(h, c.Method, c.Path, host, header); got != http.StatusOK {
			t.Errorf("%s: %s %s with its recorded headers -> %d, want 200", c.Caller, c.Method, c.Path, got)
		}
		want++
		for _, r := range edgeRoutes {
			if got := serve(h, r.method, r.path, host, header); got != http.StatusOK {
				t.Errorf("%s: %s %s (%s route) with its recorded headers -> %d, want 200", c.Caller, r.method, r.path, r.class, got)
			}
			want++
		}
	}
	if reached != want {
		t.Fatalf("recorded callers reached the handler %d times, want %d", reached, want)
	}
}

// A recorded request plus a foreign Origin must be refused, or the replay proves nothing. /health is open by
// design, so a protected route is used.
func TestRecordedCallers_TheSameRequestFromAWebPageIsRefused(t *testing.T) {
	const protected = "/tools/system.bash"
	reached := 0
	h := wrapEdge(countingHandler(&reached), "127.0.0.1:6583", quietLogger())
	for _, c := range loadRecordedCalls(t) {
		host, header := replayHeaders(c)
		if got := serve(h, http.MethodPost, protected, host, header); got != http.StatusOK {
			t.Errorf("%s: the recorded headers on a protected route -> %d, want 200", c.Caller, got)
		}
		for k, v := range map[string]string{"origin": "https://evil.example", "sec-fetch-site": "cross-site"} {
			header[k] = v
		}
		if got := serve(h, http.MethodPost, protected, host, header); got != http.StatusForbidden {
			t.Errorf("%s: the recorded request sent from a foreign site -> %d, want 403", c.Caller, got)
		}
		if got := serve(h, http.MethodPost, protected, "evil.example:6583", header); got != http.StatusForbidden {
			t.Errorf("%s: the recorded request sent to a rebinding host -> %d, want 403", c.Caller, got)
		}
	}
	if want := len(loadRecordedCalls(t)); reached != want {
		t.Fatalf("handler reached %d times, want %d (only the recorded headers without browser labels)", reached, want)
	}
}
