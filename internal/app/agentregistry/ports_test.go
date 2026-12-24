package agentregistry_test

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
)

// TestOSPortAllocator_ReturnsUsablePort covers the basic contract: Allocate
// returns a port number in the valid range and the listener is actually
// released (not leaked) after the call returns — proven by successfully
// binding that exact port again immediately afterward, which would fail
// with "address already in use" if Allocate's listener were still open.
func TestOSPortAllocator_ReturnsUsablePort(t *testing.T) {
	a := appregistry.OSPortAllocator{}
	port, err := a.Allocate(context.Background())
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("port = %d, want a valid TCP port number", port)
	}

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("port %d still bound after Allocate returned (listener leaked): %v", port, err)
	}
	l.Close()
}

// TestOSPortAllocator_ConcurrentAllocationsAreDistinct covers the
// CD-A2A-PORT-ALLOCATOR acceptance criterion directly: N concurrent
// Allocate calls must not collide, since each opens (and releases) its own
// ephemeral listener rather than sharing allocator-level state.
func TestOSPortAllocator_ConcurrentAllocationsAreDistinct(t *testing.T) {
	const n = 50
	a := appregistry.OSPortAllocator{}

	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		ports = make(map[int]int) // port -> occurrence count
		errs  []error
	)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			port, err := a.Allocate(context.Background())
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			ports[port]++
		}()
	}
	wg.Wait()

	if len(errs) != 0 {
		t.Fatalf("%d/%d Allocate calls failed: %v", len(errs), n, errs)
	}
	for port, count := range ports {
		if count > 1 {
			t.Errorf("port %d allocated %d times concurrently, want each port allocated at most once per batch", port, count)
		}
	}
}
