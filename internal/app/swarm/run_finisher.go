package swarmapp

import (
	"context"
	"fmt"
)

// RunFinisher ends a swarm run once it is complete: sealed, with every known
// worker terminal. It is the single place that latches completion, notifies
// and forgets the run, so the worker-event path and the seal call cannot drift
// apart (CD-SWARM-OPENCODE-V2-API: a seal that came after the last worker ended
// left the run server running, because only worker events checked completion).
type RunFinisher struct {
	proj     *SwarmProjection
	notifier RunCompletionNotifier
}

// NewRunFinisher wires the finisher to the projection and the notifier that
// tears the run down.
func NewRunFinisher(proj *SwarmProjection, notifier RunCompletionNotifier) *RunFinisher {
	return &RunFinisher{proj: proj, notifier: notifier}
}

// Check finishes runID when it is complete and was not finished before. It
// reports whether this call finished the run. The completion latch is spent
// once it fires: if the notifier fails, the error is returned and the run is
// forgotten anyway, as the event path always did.
func (f *RunFinisher) Check(ctx context.Context, runID string) (bool, error) {
	if runID == "" || !f.proj.TryMarkRunCompleted(runID) {
		return false, nil
	}
	err := f.notifier.NotifyRunCompleted(ctx, runID)
	f.proj.ForgetRun(runID)
	if err != nil {
		return true, fmt.Errorf("swarm: notify completion of run %q: %w", runID, err)
	}
	return true, nil
}

// Seal declares that runID's roster is final, then runs Check. When the last
// worker already ended, no worker event will come, so the seal itself must
// finish the run.
func (f *RunFinisher) Seal(ctx context.Context, runID string) (bool, error) {
	f.proj.MarkRunSealed(runID)
	return f.Check(ctx, runID)
}
