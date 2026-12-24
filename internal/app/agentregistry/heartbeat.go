package agentregistry

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

const (
	StaleTTL       = 2 * time.Minute // >2min → degraded
	StoppedTTL     = 5 * time.Minute // >5min → stopped
)

// HeartbeatService sweeps stale instances and marks them stopped.
// It runs as a background goroutine started from the composition root.
type HeartbeatService struct {
	instances  agentregistry.AgentInstanceRepo
	supervisor AgentProcessSupervisor
	clock      agentregistry.Clock
	staleTTL   time.Duration
}

// NewHeartbeatService constructs HeartbeatService.
func NewHeartbeatService(
	instances agentregistry.AgentInstanceRepo,
	supervisor AgentProcessSupervisor,
	clock agentregistry.Clock,
) *HeartbeatService {
	return &HeartbeatService{
		instances:  instances,
		supervisor: supervisor,
		clock:      clock,
		staleTTL:   StaleTTL,
	}
}

// Start runs the stale-sweep loop until ctx is cancelled.
// Call from the composition root: go svc.Start(ctx)
func (h *HeartbeatService) Start(ctx context.Context) {
	ticker := time.NewTicker(h.staleTTL / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.SweepOnce(ctx)
		}
	}
}

// SweepOnce performs a single stale-instance sweep. Exposed for tests.
func (h *HeartbeatService) SweepOnce(ctx context.Context) {
	instances, err := h.instances.FindHealthy(ctx)
	if err != nil {
		return
	}
	now := h.clock.Now()
	for i := range instances {
		elapsed := now.Sub(instances[i].LastHeartbeatAt)
		switch {
		case elapsed > StoppedTTL:
			_ = instances[i].Stop()
			_ = h.instances.Save(ctx, instances[i])
			_ = h.supervisor.Terminate(ctx, instances[i].ID)
		case elapsed > h.staleTTL:
			instances[i].Status = agentregistry.InstanceStatusDegraded
			_ = h.instances.Save(ctx, instances[i])
		}
	}
}
