package workspacehealth

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
)

// HTTPProbe executes an HTTP GET request via SSRFSafeTransport and returns
// HEALTHY on 2xx, DEGRADED otherwise.
type HTTPProbe struct {
	name   string
	url    string
	client *http.Client
}

// NewHTTPProbe constructs an HTTPProbe with the given SSRF-safe client.
func NewHTTPProbe(name, url string, transport http.RoundTripper) *HTTPProbe {
	return &HTTPProbe{
		name: name,
		url:  url,
		client: &http.Client{
			Transport: transport,
			Timeout:   5 * time.Second,
		},
	}
}

// Name implements ProbePort.
func (p *HTTPProbe) Name() string { return p.name }

// Run implements ProbePort.
func (p *HTTPProbe) Run(ctx context.Context) workspacehealth.ProbeResult {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url, nil)
	if err != nil {
		return workspacehealth.ProbeResult{
			Name:    p.name,
			Status:  workspacehealth.StatusDegraded,
			Message: fmt.Sprintf("build request: %v", err),
			Latency: time.Since(start),
		}
	}
	resp, err := p.client.Do(req)
	latency := time.Since(start)
	if err != nil {
		msg := err.Error()
		if IsBlockedErr(err) {
			msg = "SSRF_BLOCKED: " + msg
		}
		return workspacehealth.ProbeResult{
			Name:    p.name,
			Status:  workspacehealth.StatusDegraded,
			Message: msg,
			Latency: latency,
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return workspacehealth.ProbeResult{
			Name:    p.name,
			Status:  workspacehealth.StatusHealthy,
			Message: fmt.Sprintf("HTTP %d", resp.StatusCode),
			Latency: latency,
		}
	}
	return workspacehealth.ProbeResult{
		Name:    p.name,
		Status:  workspacehealth.StatusDegraded,
		Message: fmt.Sprintf("HTTP %d", resp.StatusCode),
		Latency: latency,
	}
}

// TCPProbe dials a TCP endpoint and returns HEALTHY if the connection succeeds.
type TCPProbe struct {
	name    string
	address string // host:port
}

// NewTCPProbe constructs a TCPProbe for the given host:port address.
func NewTCPProbe(name, address string) *TCPProbe {
	return &TCPProbe{name: name, address: address}
}

// Name implements ProbePort.
func (p *TCPProbe) Name() string { return p.name }

// Run implements ProbePort.
func (p *TCPProbe) Run(ctx context.Context) workspacehealth.ProbeResult {
	start := time.Now()
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", p.address)
	latency := time.Since(start)
	if err != nil {
		return workspacehealth.ProbeResult{
			Name:    p.name,
			Status:  workspacehealth.StatusDegraded,
			Message: err.Error(),
			Latency: latency,
		}
	}
	conn.Close()
	return workspacehealth.ProbeResult{
		Name:    p.name,
		Status:  workspacehealth.StatusHealthy,
		Message: "TCP connect OK",
		Latency: latency,
	}
}
