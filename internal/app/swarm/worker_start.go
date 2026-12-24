package swarmapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// StartWorkerWith: register, ensure server, provision, open session (prompt only),
// emit worker-started, watch. A failure undoes every step (contract note, "Worker = session wiring").
func (s *SwarmService) StartWorkerWith(ctx context.Context, workerID, branch, runID string, opts StartOptions) error {
	wid, err := swarm.NewWorkerID(workerID)
	if err != nil {
		return fmt.Errorf("swarm start: %w", err)
	}
	if runID == "" {
		return fmt.Errorf("swarm start: runID is required")
	}
	rt, err := swarm.NormalizeRuntimeKind(string(opts.Runtime))
	if err != nil {
		return fmt.Errorf("swarm start: %w", err)
	}
	opts.Runtime = rt
	pool := opts.Pool
	if pool == "" {
		pool = swarm.InferPoolKind(rt, opts.ProviderID)
	} else if !pool.Valid() {
		return fmt.Errorf("swarm start: unsupported pool %q", pool)
	}
	if opts.Prompt != "" && s.registry == nil {
		return fmt.Errorf("swarm start: worker %q has a prompt but worker sessions are not wired", workerID)
	}
	acquiredLocal := false
	if pool == swarm.PoolLocal && s.localSem != nil {
		if err := s.localSem.Acquire(workerID); err != nil {
			return fmt.Errorf("swarm start: %w", err)
		}
		acquiredLocal = true
	}
	rollbackLocal := func() {
		if acquiredLocal && s.localSem != nil {
			s.localSem.Release(workerID)
		}
	}
	if s.router != nil {
		if err := s.router.BindWorker(runID, workerID, rt); err != nil {
			rollbackLocal()
			return fmt.Errorf("swarm start: %w", err)
		}
	}
	if s.registry != nil {
		if err := s.registry.Register(ctx, runID, workerID); err != nil {
			if s.router != nil {
				s.router.UnbindWorker(workerID)
			}
			rollbackLocal()
			return fmt.Errorf("swarm start: %w", err)
		}
	}
	if s.supervisor != nil {
		if err := s.supervisor.EnsureBackend(ctx, runID, rt); err != nil {
			return s.abandon(ctx, runID, workerID, fmt.Errorf("swarm start: ensure %s backend for run %q: %w", rt, runID, err))
		}
	} else if s.opencode != nil {
		if _, _, err := s.opencode.EnsureServer(ctx, runID); err != nil {
			return s.abandon(ctx, runID, workerID, fmt.Errorf("swarm start: ensure opencode server for run %q: %w", runID, err))
		}
	}
	dir, err := s.provisioner.Provision(ctx, workerID, branch)
	if err != nil {
		return s.abandon(ctx, runID, workerID, fmt.Errorf("swarm start: provision worker %q: %w", workerID, err))
	}
	var sessionID string
	var promptMs int64
	if opts.Prompt != "" {
		if sessionID, promptMs, err = s.openSession(ctx, runID, workerID, dir, opts); err != nil {
			return s.abandon(ctx, runID, workerID, s.release(ctx, workerID, err))
		}
		s.registry.SetSession(workerID, sessionID)
	}
	if err := s.emit(ctx, wid, runID, swarm.EventWorkerStarted, func(ev *swarm.SwarmEvent) {}); err != nil {
		if sessionID != "" {
			s.dropSessions(ctx, runID, workerID, []string{sessionID})
		}
		return s.abandon(ctx, runID, workerID, s.release(ctx, workerID, err))
	}
	if s.registry != nil {
		s.registry.MarkReady(workerID)
	}
	if sessionID != "" {
		s.watcher.Watch(runID, workerID, sessionID, promptMs)
	}
	return nil
}

// openSession creates the session with the tag title, then sends the prompt.
// A rejected call leaves nothing; a lost answer is reconciled by the tag.
func (s *SwarmService) openSession(ctx context.Context, runID, workerID, dir string, opts StartOptions) (string, int64, error) {
	if dir == "" {
		return "", 0, fmt.Errorf("swarm start: worker %q has no host directory for its session", workerID)
	}
	tag := SessionTag{RunID: runID, WorkerID: workerID}
	sessionID, err := s.sessions.Create(ctx, OpenSessionRequest{
		Tag:        tag,
		Directory:  dir,
		ProviderID: opts.ProviderID,
		ModelID:    opts.ModelID,
		Runtime:    opts.Runtime,
		Sandbox:    opts.Sandbox,
		MaxTurns:   opts.MaxTurns,
		Env:        opts.Env,
	})
	if err != nil {
		err = fmt.Errorf("swarm start: create the session of worker %q: %w", workerID, err)
		if errors.Is(err, ErrSessionAnswerLost) {
			err = errors.Join(err, s.reconcile(ctx, runID, workerID, tag))
		}
		return "", 0, err
	}
	promptMs, err := s.sessions.Prompt(ctx, runID, sessionID, opts.Prompt)
	if err != nil {
		err = fmt.Errorf("swarm start: send the prompt of worker %q to session %s: %w", workerID, sessionID, err)
		s.dropSessions(ctx, runID, workerID, []string{sessionID})
		return "", 0, err
	}
	return sessionID, promptMs, nil
}

// reconcile finds the sessions a lost create may have made, then drops them.
func (s *SwarmService) reconcile(ctx context.Context, runID, workerID string, tag SessionTag) error {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	ids, err := s.sessions.Find(c, runID, tag)
	if err != nil {
		return fmt.Errorf("swarm start: find the sessions tagged %q after a lost answer: %w", tag.Title(), err)
	}
	s.dropSessions(ctx, runID, workerID, ids)
	return nil
}

// dropSessions aborts and deletes each session, best effort, logged by id.
func (s *SwarmService) dropSessions(ctx context.Context, runID, workerID string, ids []string) {
	for _, id := range ids {
		s.finalizer.dropSession(context.WithoutCancel(ctx), runID, workerID, id, true)
	}
}

// release undoes the worktree of a failed start and keeps the start error first.
func (s *SwarmService) release(ctx context.Context, workerID string, cause error) error {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := s.provisioner.Release(c, workerID); err != nil {
		return errors.Join(cause, fmt.Errorf("swarm start: release worker %q after the failed start: %w", workerID, err))
	}
	return cause
}

// abandon unregisters a worker whose start failed. With no other worker in the
// run, the registry stops the run server.
func (s *SwarmService) abandon(ctx context.Context, runID, workerID string, cause error) error {
	s.releaseWorkerResources(workerID)
	if s.registry == nil {
		return cause
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := s.registry.Unregister(c, runID, workerID, true); err != nil {
		slog.Error("swarm: stop of the run server after a failed start failed", "run", runID, "worker", workerID, "err", err)
		return errors.Join(cause, err)
	}
	return cause
}
