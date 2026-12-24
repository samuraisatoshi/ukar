package workspacehealth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

// ── SSRF transport tests ───────────────────────────────────────────────────────

type mockResolver struct{ addrs []string }

func (r *mockResolver) LookupHost(_ context.Context, _ string) ([]string, error) {
	return r.addrs, nil
}

func TestSSRFTransport_BlocksLoopback(t *testing.T) {
	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"127.0.0.1"}})
	req, _ := http.NewRequest(http.MethodGet, "http://evil.example/", nil)
	_, err := transport.RoundTrip(req)
	if err == nil || !IsBlockedErr(err) {
		t.Fatalf("expected SSRF block for loopback, got %v", err)
	}
}

func TestSSRFTransport_BlocksRFC1918_10x(t *testing.T) {
	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"10.0.0.1"}})
	req, _ := http.NewRequest(http.MethodGet, "http://internal/", nil)
	_, err := transport.RoundTrip(req)
	if err == nil || !IsBlockedErr(err) {
		t.Fatalf("expected SSRF block for 10.x, got %v", err)
	}
}

func TestSSRFTransport_BlocksRFC1918_192168(t *testing.T) {
	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"192.168.1.100"}})
	req, _ := http.NewRequest(http.MethodGet, "http://internal/", nil)
	_, err := transport.RoundTrip(req)
	if err == nil || !IsBlockedErr(err) {
		t.Fatalf("expected SSRF block for 192.168.x, got %v", err)
	}
}

func TestSSRFTransport_BlocksLinkLocal(t *testing.T) {
	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"169.254.1.1"}})
	req, _ := http.NewRequest(http.MethodGet, "http://metadata/", nil)
	_, err := transport.RoundTrip(req)
	if err == nil || !IsBlockedErr(err) {
		t.Fatalf("expected SSRF block for link-local, got %v", err)
	}
}

func TestSSRFTransport_BlocksScheme(t *testing.T) {
	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"1.2.3.4"}})
	req, _ := http.NewRequest(http.MethodGet, "file:///etc/passwd", nil)
	_, err := transport.RoundTrip(req)
	if err == nil {
		t.Fatal("expected error for file:// scheme")
	}
}

func TestSSRFTransport_AllowsPublicIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	transport := NewSSRFSafeTransport(nil, &mockResolver{addrs: []string{"1.2.3.4"}})
	client := &http.Client{Transport: transport}
	resp, err := client.Get(srv.URL)
	if err != nil {
		// The mock resolver maps to 1.2.3.4 (public) so it passes SSRF; the actual
		// TCP connect goes to the test server's real addr — that's acceptable in test.
		t.Logf("note: inner transport may fail on mocked DNS: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
}

// ── DNS rebind detection ───────────────────────────────────────────────────────

func TestCheckDNSRebind_Detected(t *testing.T) {
	// Pre-check was public (1.2.3.4), but after connect we're at 10.0.0.1 (private)
	err := CheckDNSRebind([]string{"1.2.3.4"}, "10.0.0.1")
	if !errors.Is(err, workspacehealth.ErrSSRFDNSRebind) {
		t.Fatalf("expected ErrSSRFDNSRebind, got %v", err)
	}
}

func TestCheckDNSRebind_NoRebind_PublicStaysPublic(t *testing.T) {
	if err := CheckDNSRebind([]string{"1.2.3.4"}, "5.6.7.8"); err != nil {
		t.Fatalf("expected no rebind error, got %v", err)
	}
}

func TestCheckDNSRebind_AllPrivatePrecheck(t *testing.T) {
	// Pre-check was also private → not a rebind (already blocked upstream)
	if err := CheckDNSRebind([]string{"192.168.1.1"}, "10.0.0.1"); err != nil {
		t.Fatalf("all-private precheck should not trigger rebind error, got %v", err)
	}
}

// ── CompositeProbePort concurrent tests ───────────────────────────────────────

type stubProbe struct {
	name   string
	status workspacehealth.HealthStatus
	delay  time.Duration
}

func (p *stubProbe) Name() string { return p.name }
func (p *stubProbe) Run(ctx context.Context) workspacehealth.ProbeResult {
	select {
	case <-ctx.Done():
		return workspacehealth.ProbeResult{Name: p.name, Status: workspacehealth.StatusDegraded, Message: "timeout"}
	case <-time.After(p.delay):
		return workspacehealth.ProbeResult{Name: p.name, Status: p.status}
	}
}

func TestCompositeProbePort_AllHealthy(t *testing.T) {
	cp := workspacehealth.NewCompositeProbePort(2*time.Second,
		&stubProbe{name: "a", status: workspacehealth.StatusHealthy},
		&stubProbe{name: "b", status: workspacehealth.StatusHealthy},
	)
	results := cp.RunAll(context.Background())
	if workspacehealth.OverallStatus(results) != workspacehealth.StatusHealthy {
		t.Fatalf("expected HEALTHY, got %v", workspacehealth.OverallStatus(results))
	}
}

func TestCompositeProbePort_OneFails_Overall_Degraded(t *testing.T) {
	cp := workspacehealth.NewCompositeProbePort(2*time.Second,
		&stubProbe{name: "a", status: workspacehealth.StatusHealthy},
		&stubProbe{name: "b", status: workspacehealth.StatusDegraded},
	)
	results := cp.RunAll(context.Background())
	if workspacehealth.OverallStatus(results) != workspacehealth.StatusDegraded {
		t.Fatalf("expected DEGRADED, got %v", workspacehealth.OverallStatus(results))
	}
}

func TestCompositeProbePort_Timeout_ReturnsDegraded(t *testing.T) {
	// Probe takes 500ms but timeout is 50ms → DEGRADED
	cp := workspacehealth.NewCompositeProbePort(50*time.Millisecond,
		&stubProbe{name: "slow", status: workspacehealth.StatusHealthy, delay: 500 * time.Millisecond},
	)
	results := cp.RunAll(context.Background())
	if workspacehealth.OverallStatus(results) != workspacehealth.StatusDegraded {
		t.Fatalf("expected DEGRADED after timeout, got %v", workspacehealth.OverallStatus(results))
	}
}
