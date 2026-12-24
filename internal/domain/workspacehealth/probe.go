package workspacehealth

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ProbeResult is the outcome of a single health probe execution.
type ProbeResult struct {
	Name    string
	Status  HealthStatus
	Message string
	Latency time.Duration
}

// ProbePort is the secondary port for executing a single health check probe.
// Implementations live in internal/infra; domain logic depends only on this
// abstraction (Dependency Inversion Principle).
type ProbePort interface {
	// Name returns the probe identifier (used in ProbeResult.Name).
	Name() string

	// Run executes the probe. Returns ProbeResult with Status=DEGRADED on
	// failure; implementations must respect context cancellation and must not
	// leak goroutines after the context is done.
	Run(ctx context.Context) ProbeResult
}

// CompositeProbePort multiplexes N probes concurrently. Each probe runs with
// the provided context timeout. The composite result is HEALTHY only if every
// probe returns HEALTHY; DEGRADED otherwise.
type CompositeProbePort struct {
	probes  []ProbePort
	timeout time.Duration
}

// NewCompositeProbePort constructs a composite with the given per-probe timeout.
func NewCompositeProbePort(timeout time.Duration, probes ...ProbePort) *CompositeProbePort {
	return &CompositeProbePort{probes: probes, timeout: timeout}
}

// RunAll executes all probes concurrently and collects results. Blocks until
// all probes complete or their context is cancelled. No goroutine leaks.
func (c *CompositeProbePort) RunAll(ctx context.Context) []ProbeResult {
	pCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	results := make([]ProbeResult, len(c.probes))
	var wg sync.WaitGroup
	for i, p := range c.probes {
		wg.Add(1)
		go func(idx int, probe ProbePort) {
			defer wg.Done()
			results[idx] = probe.Run(pCtx)
		}(i, p)
	}
	wg.Wait()
	return results
}

// OverallStatus derives the aggregate health from probe results.
// Returns HEALTHY only if every result is HEALTHY.
func OverallStatus(results []ProbeResult) HealthStatus {
	if len(results) == 0 {
		return StatusUnknown
	}
	for _, r := range results {
		if r.Status != StatusHealthy {
			return StatusDegraded
		}
	}
	return StatusHealthy
}

// HealthCheckResult bundles the aggregate status with individual probe results.
type HealthCheckResult struct {
	WorkspaceID string
	Overall     HealthStatus
	Probes      []ProbeResult
	CheckedAt   time.Time
}

// HealthCheckService runs all probes for a workspace and returns an aggregate result.
type HealthCheckService struct {
	composite *CompositeProbePort
}

// NewHealthCheckService constructs a HealthCheckService with the given composite probe.
func NewHealthCheckService(composite *CompositeProbePort) *HealthCheckService {
	return &HealthCheckService{composite: composite}
}

// Run executes all probes and returns the aggregate HealthCheckResult.
func (s *HealthCheckService) Run(ctx context.Context, workspaceID string, clock func() time.Time) HealthCheckResult {
	if clock == nil {
		clock = time.Now
	}
	results := s.composite.RunAll(ctx)
	return HealthCheckResult{
		WorkspaceID: workspaceID,
		Overall:     OverallStatus(results),
		Probes:      results,
		CheckedAt:   clock(),
	}
}

// ErrSSRFDNSRebind is returned when a DNS rebinding attack is detected.
var ErrSSRFDNSRebind = errors.New("SSRF_DNS_REBIND")
