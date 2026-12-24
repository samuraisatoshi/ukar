package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
)

// serveConn runs one request/response cycle of srv.Handler over a single
// accepted connection, so the test exercises the real http.Server ConnContext
// wiring (which stamps peercred) without opening a network port for TCP or a
// fixed path collision for UDS.
func serveOne(srv *http.Server, ln net.Listener) {
	go func() {
		_ = srv.Serve(ln)
	}()
}

// CD-1277: the server's ConnContext stamps peer credentials for a Unix-socket
// client (UID == current process) and leaves a TCP client without any — proving
// the dual-listen anchor works and the TCP path is unaffected.
func TestNewServer_ConnContextStampsPeerCredOnUDSOnly(t *testing.T) {
	srv := NewServer("127.0.0.1:0", "test", "", nil, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /whoami", func(w http.ResponseWriter, r *http.Request) {
			pc := peercred.FromContext(r.Context())
			fmt.Fprintf(w, "ok=%t uid=%d", pc.OK, pc.UID)
		})
	})

	// --- UDS path ---
	dir, err := os.MkdirTemp("/tmp", "pc")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	uln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer uln.Close()
	serveOne(srv, uln)

	udsClient := &http.Client{Transport: &http.Transport{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return net.Dial("unix", sock)
		},
	}}
	body := getBody(t, udsClient, "http://unix/whoami")
	want := fmt.Sprintf("ok=true uid=%d", os.Getuid())
	if body != want {
		t.Fatalf("UDS whoami = %q, want %q", body, want)
	}

	// --- TCP path (same server) ---
	tln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer tln.Close()
	serveOne(srv, tln)

	tcpBody := getBody(t, http.DefaultClient, "http://"+tln.Addr().String()+"/whoami")
	if tcpBody != "ok=false uid=0" {
		t.Fatalf("TCP whoami = %q, want %q (peercred must be absent on TCP)", tcpBody, "ok=false uid=0")
	}
}

func getBody(t *testing.T, c *http.Client, url string) string {
	t.Helper()
	var lastErr error
	// The Serve goroutine may not be ready on the first attempt.
	for i := 0; i < 20; i++ {
		resp, err := c.Get(url)
		if err != nil {
			lastErr = err
			time.Sleep(25 * time.Millisecond)
			continue
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	t.Fatalf("GET %s failed: %v", url, lastErr)
	return ""
}
