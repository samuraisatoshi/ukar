package agentregistry

import (
	"context"
	"log/slog"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// HandoffSweepInterval is how often HandoffTimeoutService checks for
// pending/acknowledged handoffs whose ack_deadline has passed. Coupled by
// design to the ack deadline set at handoff creation (session.go, currently
// 2min) — keep this well under that deadline so detection latency stays a
// small fraction of it; changing one without the other shifts that ratio.
const HandoffSweepInterval = 1 * time.Minute

// HandoffTimeoutService sweeps handoffs stuck past their ack_deadline and
// marks them timed out. Mirrors HeartbeatService's sweep pattern — a handoff
// whose target never acknowledges (e.g. the target instance has no real
// process behind it) would otherwise stay pending forever.
// It runs as a background goroutine started from the composition root.
type HandoffTimeoutService struct {
	handoffs agentregistry.HandoffRepo
	clock    agentregistry.Clock
}

// NewHandoffTimeoutService constructs a HandoffTimeoutService.
func NewHandoffTimeoutService(handoffs agentregistry.HandoffRepo, clock agentregistry.Clock) *HandoffTimeoutService {
	return &HandoffTimeoutService{handoffs: handoffs, clock: clock}
}

// Start runs the timeout-sweep loop until ctx is cancelled. Sweeps once
// immediately so handoffs already stuck past their deadline (e.g. before a
// restart) don't wait a full interval. Call from the composition root:
// go svc.Start(ctx)
func (h *HandoffTimeoutService) Start(ctx context.Context) {
	h.SweepOnce(ctx)
	ticker := time.NewTicker(HandoffSweepInterval)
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

// SweepOnce performs a single timeout sweep. Exposed for tests. Uses a
// conditional UPDATE (MarkTimedOut) rather than a full read-modify-write
// Save — a handoff acked/completed by its target between the SELECT and
// this call is never clobbered back to timeout.
func (h *HandoffTimeoutService) SweepOnce(ctx context.Context) {
	timedOut, err := h.handoffs.FindPendingTimedOut(ctx, h.clock.Now())
	if err != nil {
		slog.Error("handoff timeout: find pending timed out failed", "err", err)
		return
	}
	for i := range timedOut {
		if _, err := h.handoffs.MarkTimedOut(ctx, timedOut[i].ID); err != nil {
			slog.Error("handoff timeout: mark timed out failed", "handoff_id", timedOut[i].ID, "err", err)
		}
	}
}
