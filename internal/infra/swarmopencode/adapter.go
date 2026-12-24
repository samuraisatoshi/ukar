// Package swarmopencode wires internal/infra/opencodeserve's process
// supervisor to the swarm run lifecycle (CD-SWARM-OPENCODE-WIRING,
// EP-SWARM-OPENCODE-BACKEND): Adapter implements swarmapp.OpenCodeServerStarter
// (consumed by SwarmService.StartWorker) and swarmapp.RunCompletionNotifier
// (consumed by the swarmTapEmitter once a run is sealed and every worker is
// terminal), composing the process supervisor with a durable, best-effort
// observability record of each run's server.
package swarmopencode

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// Record is the durable, observability-only row for one run's opencode serve
// process. password is deliberately absent — see migration 0115's comment:
// it is a live credential needed only by the in-memory Supervisor/Client that
// already hold it, and persisting it would be a credential at rest with no
// operational upside.
type Record struct {
	RunID       string
	WorkspaceID string
	Port        int
	PID         int
	CreatedAt   time.Time
	LastSeen    time.Time
}

// Recorder persists Records. Implementations must treat Upsert/Delete as
// best-effort from the caller's perspective: Adapter logs write failures but
// never fails EnsureServer/NotifyRunCompleted over them, since this table is
// a shadow copy for observability, not a dependency the running server
// process or worker lifecycle relies on.
type Recorder interface {
	Upsert(ctx context.Context, rec Record) error
	Delete(ctx context.Context, runID string) error
}

// clock supplies wall-clock time; systemClock is used in production.
type clock interface{ Now() time.Time }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// serverSupervisor is the subset of *opencodeserve.Supervisor's API Adapter
// needs. Declared as an interface (not the concrete type) purely for
// testability — *opencodeserve.Supervisor satisfies it structurally, so the
// composition root passes one in directly with no adapting glue.
type serverSupervisor interface {
	EnsureServer(ctx context.Context, runID string) (port int, password string, err error)
	StopServer(runID string) error
	PID(runID string) (pid int, ok bool)
}

// Adapter composes a serverSupervisor with a Recorder.
type Adapter struct {
	supervisor  serverSupervisor
	recorder    Recorder
	workspaceID string
	clock       clock
}

// NewAdapter returns an Adapter for workspaceID, backed by supervisor and rec.
func NewAdapter(supervisor serverSupervisor, rec Recorder, workspaceID string) *Adapter {
	return &Adapter{supervisor: supervisor, recorder: rec, workspaceID: workspaceID, clock: systemClock{}}
}

var (
	_ swarmapp.OpenCodeServerStarter = (*Adapter)(nil)
	_ swarmapp.RunCompletionNotifier = (*Adapter)(nil)
)

// EnsureServer starts (or reuses) runID's opencode serve process and
// best-effort persists a Record of its port/PID. A persistence failure is
// logged, not propagated — the server itself started successfully, which is
// the only thing StartWorker's caller actually depends on.
func (a *Adapter) EnsureServer(ctx context.Context, runID string) (int, string, error) {
	port, password, err := a.supervisor.EnsureServer(ctx, runID)
	if err != nil {
		return 0, "", fmt.Errorf("swarmopencode: ensure server for run %q: %w", runID, err)
	}

	pid, _ := a.supervisor.PID(runID)
	now := a.clock.Now()
	rec := Record{RunID: runID, WorkspaceID: a.workspaceID, Port: port, PID: pid, CreatedAt: now, LastSeen: now}
	if recErr := a.recorder.Upsert(ctx, rec); recErr != nil {
		slog.Error("swarmopencode: persist run server record failed", "runID", runID, "err", recErr)
	}
	return port, password, nil
}

// NotifyRunCompleted stops runID's opencode serve process and removes its
// persisted Record. Stopping the process is NOT best-effort — a failure
// there is a real leaked process and must surface — but the record deletion
// that follows is best-effort like every other Recorder write, logged rather
// than propagated.
func (a *Adapter) NotifyRunCompleted(ctx context.Context, runID string) error {
	if err := a.supervisor.StopServer(runID); err != nil {
		return fmt.Errorf("swarmopencode: stop server for run %q: %w", runID, err)
	}
	if err := a.recorder.Delete(ctx, runID); err != nil {
		slog.Error("swarmopencode: delete run server record failed", "runID", runID, "err", err)
	}
	return nil
}
