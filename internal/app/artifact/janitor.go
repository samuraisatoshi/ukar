package artifact

import (
	"context"
	"fmt"
	"time"
)

// Sweep drops expired payloads, retries failed deletes, deletes orphans past the grace period and recounts the rest.
func (s *Store) Sweep(ctx context.Context) error {
	if s.unavailable != nil {
		return s.unavailable
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("artifact: sweep: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Clock()
	s.expireLocked(now)
	s.retryPendingLocked()
	if err := s.sweepOrphansLocked(now); err != nil {
		return err
	}
	s.lastSweep = now
	return nil
}

// expireLocked drops expired entries using only the in-memory index.
func (s *Store) expireLocked(now time.Time) {
	for id, m := range s.index {
		if s.expired(m, now) {
			s.dropLocked(id)
		}
	}
}

func (s *Store) sweepOrphansLocked(now time.Time) error {
	orphans, err := s.blobs.Orphans()
	if err != nil {
		return fmt.Errorf("artifact: list orphans: %w", err)
	}
	var kept int64
	var firstErr error
	for _, o := range orphans {
		if now.Sub(o.Modified) < s.opt.OrphanGrace {
			kept += o.Size
			continue
		}
		if err := s.blobs.DeleteOrphan(o.Name); err != nil {
			kept += o.Size
			if firstErr == nil {
				firstErr = fmt.Errorf("artifact: delete orphan %s: %w", o.Name, err)
			}
		}
	}
	s.orphanBytes = kept
	return firstErr
}

// RunJanitor sweeps every interval until ctx ends; errors go to onErr.
func (s *Store) RunJanitor(ctx context.Context, interval time.Duration, onErr func(error)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
				onErr(err)
			}
		}
	}
}
