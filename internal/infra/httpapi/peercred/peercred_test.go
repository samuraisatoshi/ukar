package peercred

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// dialUDS spins up a Unix-socket listener, accepts one connection, and returns
// the PeerCred the server extracts from the accepted (server-side) conn.
func acceptedPeerCred(t *testing.T) PeerCred {
	t.Helper()
	// Short base dir: macOS caps the Unix socket path at ~104 bytes, and the
	// default t.TempDir() (/var/folders/...) overflows it.
	dir, err := os.MkdirTemp("/tmp", "pc")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "t.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	var (
		wg sync.WaitGroup
		pc PeerCred
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer conn.Close()
		pc = FromConn(conn)
	}()

	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial unix: %v", err)
	}
	defer c.Close()
	wg.Wait()
	return pc
}

// CD-1277 AC: peercred is extracted from a real Unix socket and the UID matches
// the current process (client and server are the same process/user here).
func TestFromConn_UnixSocketYieldsCurrentUID(t *testing.T) {
	pc := acceptedPeerCred(t)
	if !pc.OK {
		t.Fatalf("expected peercred OK on unix socket (platform must support SO_PEERCRED/LOCAL_PEERCRED)")
	}
	if pc.UID != os.Getuid() {
		t.Fatalf("peer UID = %d, want current uid %d", pc.UID, os.Getuid())
	}
}

// CD-1277 AC: a TCP (non-Unix) connection carries no peer identity — the TCP
// path must be unaffected by the anchor.
func TestFromConn_TCPHasNoPeerCred(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer ln.Close()

	var (
		wg sync.WaitGroup
		pc PeerCred
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, aerr := ln.Accept()
		if aerr != nil {
			return
		}
		defer conn.Close()
		pc = FromConn(conn)
	}()

	c, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer c.Close()
	wg.Wait()

	if pc.OK {
		t.Fatalf("TCP conn must not yield peercred, got %+v", pc)
	}
}

// CD-1277 AC: AuthorizeBootstrap authorizes only the owner UID and refuses when
// there is no peer identity (loopback TCP) or the UID differs.
func TestAuthorizeBootstrap(t *testing.T) {
	uid := os.Getuid()

	authed := WithContext(context.Background(), PeerCred{UID: uid, PID: 1, OK: true})
	if !AuthorizeBootstrap(authed, uid) {
		t.Fatalf("owner UID over an authenticated socket must be authorized")
	}

	wrongUID := WithContext(context.Background(), PeerCred{UID: uid + 1, PID: 1, OK: true})
	if AuthorizeBootstrap(wrongUID, uid) {
		t.Fatalf("a different UID must be refused")
	}

	// No peercred in context (e.g. loopback TCP) → refused.
	if AuthorizeBootstrap(context.Background(), uid) {
		t.Fatalf("absence of peer identity must be refused")
	}

	// Present but OK=false → refused.
	notOK := WithContext(context.Background(), PeerCred{UID: uid, OK: false})
	if AuthorizeBootstrap(notOK, uid) {
		t.Fatalf("OK=false peercred must be refused")
	}
}
