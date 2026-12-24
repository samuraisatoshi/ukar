package lsp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
)

// ── wire helpers ──────────────────────────────────────────────────────────────

// pipePair returns pipes for a client↔server conversation.
// cw/cr are used by the JSON-RPC client; sr/sw are used by the mock server.
func pipePair() (cw io.WriteCloser, cr io.Reader, sr io.Reader, sw io.WriteCloser) {
	csr, csw := io.Pipe() // client→server
	scr, scw := io.Pipe() // server→client
	return csw, scr, csr, scw
}

// lspResponse writes a Content-Length-framed JSON-RPC 2.0 response.
func lspResponse(w io.Writer, id int64, result any) {
	type envelope struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Result  any    `json:"result"`
	}
	body, _ := json.Marshal(envelope{JSONRPC: "2.0", ID: id, Result: result})
	fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body))
	_, _ = w.Write(body)
}

// readLSPMessage reads and discards one full Content-Length-framed message
// from r. Used by the mock server to synchronize with the client's Call()
// before sending a response.
func readLSPMessage(r io.Reader) {
	br := bufio.NewReader(r)
	contentLen := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if rest, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			contentLen, _ = strconv.Atoi(strings.TrimSpace(rest))
		}
	}
	if contentLen > 0 {
		_, _ = io.ReadFull(br, make([]byte, contentLen))
	}
}

// ── TestJSONRPCClient_CallRoundTrip ──────────────────────────────────────────

func TestJSONRPCClient_CallRoundTrip(t *testing.T) {
	cw, cr, sr, sw := pipePair()

	go func() {
		readLSPMessage(sr) // wait for the real request so pending[id] is registered
		lspResponse(sw, 1, map[string]string{"ok": "true"})
		sw.Close()
	}()

	client := lsp.NewJSONRPCClient(cw, cr)
	var result map[string]string
	if err := client.Call(context.Background(), "test/method", map[string]string{"param": "v"}, &result); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if result["ok"] != "true" {
		t.Errorf("result = %v, want ok=true", result)
	}
}

// ── TestJSONRPCClient_ServerCloseAfterRequest ─────────────────────────────────

func TestJSONRPCClient_ServerCloseAfterRequest(t *testing.T) {
	cw, cr, sr, sw := pipePair()

	// Server receives the request then closes without responding.
	go func() {
		readLSPMessage(sr)
		sw.Close() // EOF → readLoop signals error to pending channel
	}()

	client := lsp.NewJSONRPCClient(cw, cr)
	if err := client.Call(context.Background(), "test/method", nil, nil); err == nil {
		t.Fatal("expected error when server closes without responding, got nil")
	}
}

// ── TestJSONRPCClient_ContentLengthFraming ───────────────────────────────────

func TestJSONRPCClient_ContentLengthFraming(t *testing.T) {
	cw, cr, sr, sw := pipePair()

	captured := make(chan string, 1)
	go func() {
		// TeeReader copies every byte read by readLSPMessage into the buffer,
		// avoiding the double-read bug (raw Read + readLSPMessage on same pipe).
		var buf strings.Builder
		tee := io.TeeReader(sr, &buf)
		readLSPMessage(tee)
		captured <- buf.String()
		lspResponse(sw, 1, "pong")
		sw.Close()
	}()

	client := lsp.NewJSONRPCClient(cw, cr)
	_ = client.Call(context.Background(), "ping", nil, nil)

	raw := <-captured
	if !strings.Contains(raw, "Content-Length:") {
		t.Errorf("expected Content-Length header in wire message, got: %q", raw)
	}
	if !strings.Contains(raw, `"method":"ping"`) {
		t.Errorf("expected method field in wire message, got: %q", raw)
	}
}

// ── TestJSONRPCClient_MultipleSequentialCalls ────────────────────────────────

func TestJSONRPCClient_MultipleSequentialCalls(t *testing.T) {
	cw, cr, sr, sw := pipePair()

	go func() {
		readLSPMessage(sr)
		lspResponse(sw, 1, "first")
		readLSPMessage(sr)
		lspResponse(sw, 2, "second")
		sw.Close()
	}()

	client := lsp.NewJSONRPCClient(cw, cr)

	var r1, r2 string
	if err := client.Call(context.Background(), "m1", nil, &r1); err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if err := client.Call(context.Background(), "m2", nil, &r2); err != nil {
		t.Fatalf("call 2: %v", err)
	}
	if r1 != "first" {
		t.Errorf("call 1 result = %q, want first", r1)
	}
	if r2 != "second" {
		t.Errorf("call 2 result = %q, want second", r2)
	}
}

// ── TestRegistry_Probe_Known ──────────────────────────────────────────────────

func TestRegistry_Probe_Known(t *testing.T) {
	reg := lsp.NewRegistry(map[string][]string{"testlang": {"sh"}})
	res := reg.Probe("testlang")
	if res.Status != lsp.ProbeStatusOK {
		t.Errorf("expected ok for testlang→sh, got %s", res.Status)
	}
	if res.Path == "" {
		t.Error("expected non-empty Path when status=ok")
	}
}

// ── TestRegistry_Probe_Missing ────────────────────────────────────────────────

func TestRegistry_Probe_Missing(t *testing.T) {
	reg := lsp.NewRegistry(map[string][]string{"ghost": {"definitely-not-a-real-binary-xyz123"}})
	res := reg.Probe("ghost")
	if res.Status != lsp.ProbeStatusMissing {
		t.Errorf("expected missing, got %s", res.Status)
	}
}

// ── TestRegistry_Probe_Unknown ────────────────────────────────────────────────

func TestRegistry_Probe_Unknown(t *testing.T) {
	res := lsp.NewRegistry(map[string][]string{}).Probe("cobol")
	if res.Status != lsp.ProbeStatusMissing {
		t.Errorf("expected missing for unknown language, got %s", res.Status)
	}
}

// ── TestRegistry_ProbeAll ─────────────────────────────────────────────────────

func TestRegistry_ProbeAll(t *testing.T) {
	reg := lsp.NewRegistry(map[string][]string{
		"a": {"sh"},
		"b": {"definitely-missing-xyz"},
	})
	results := reg.ProbeAll()
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	ok, missing := 0, 0
	for _, r := range results {
		if r.Status == lsp.ProbeStatusOK {
			ok++
		} else {
			missing++
		}
	}
	if ok != 1 || missing != 1 {
		t.Errorf("expected 1 ok + 1 missing, got %d ok %d missing", ok, missing)
	}
}

// ── TestRegistry_CaseInsensitive ──────────────────────────────────────────────

func TestRegistry_CaseInsensitive(t *testing.T) {
	reg := lsp.NewRegistry(map[string][]string{"Go": {"sh"}})
	if res := reg.Probe("GO"); res.Status != lsp.ProbeStatusOK {
		t.Errorf("probe should be case-insensitive, got %s", res.Status)
	}
}

// ── TestRegistry_DefaultContainsSwift ────────────────────────────────────────

func TestRegistry_DefaultContainsSwift(t *testing.T) {
	res := lsp.DefaultRegistry.Probe("swift")
	if res.Binary != "sourcekit-lsp" {
		t.Errorf("swift binary = %q, want sourcekit-lsp", res.Binary)
	}
}
