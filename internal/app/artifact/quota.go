package artifact

import (
	"errors"
	"fmt"
)

// ErrQuotaFull is returned by Put when no eviction can free enough room (HTTP 507).
var ErrQuotaFull = errors.New("reference store full: retry later")

// totalLocked is every byte the store holds: indexed payloads, orphans and deletes still pending.
func (s *Store) totalLocked() int64 { return s.used + s.orphanBytes + s.pendingBytes }

// makeRoomLocked frees room for size bytes of ws: first the oldest refs of ws (its 50 MB share),
// then, while the global quota is exceeded, the oldest refs of the workspace holding the most bytes.
func (s *Store) makeRoomLocked(ws string, size int64) error {
	for s.usedByWS[ws]+size > s.opt.WorkspaceShare {
		if !s.evictOldestLocked(ws) {
			return fmt.Errorf("%w: %d bytes exceed the workspace share of %d", ErrQuotaFull, size, s.opt.WorkspaceShare)
		}
	}
	for s.totalLocked()+size > s.opt.MaxBytes {
		if !s.evictOldestLocked(s.biggestWorkspaceLocked()) {
			return fmt.Errorf("%w: quota held by %d orphan bytes (dropped after %s) and %d bytes of pending deletes",
				ErrQuotaFull, s.orphanBytes, s.opt.OrphanGrace, s.pendingBytes)
		}
	}
	return nil
}

// biggestWorkspaceLocked returns the workspace with the most indexed bytes (ties: smallest id).
func (s *Store) biggestWorkspaceLocked() string {
	best, bestBytes := "", int64(-1)
	for ws, n := range s.usedByWS {
		if n > bestBytes || (n == bestBytes && ws < best) {
			best, bestBytes = ws, n
		}
	}
	return best
}

// evictOldestLocked drops the oldest ref of ws; false when ws has none.
func (s *Store) evictOldestLocked(ws string) bool {
	var oldest Meta
	found := false
	for _, m := range s.index {
		if m.WorkspaceID != ws {
			continue
		}
		if !found || olderThan(m, oldest) {
			oldest, found = m, true
		}
	}
	if found {
		s.dropLocked(oldest.ID)
	}
	return found
}

func olderThan(a, b Meta) bool {
	if !a.Created.Equal(b.Created) {
		return a.Created.Before(b.Created)
	}
	return a.Seq < b.Seq
}

func (s *Store) addIndexLocked(m Meta) {
	s.index[m.ID] = m
	s.used += m.Size
	s.usedByWS[m.WorkspaceID] += m.Size
}

func (s *Store) removeIndexLocked(id string) (Meta, bool) {
	m, ok := s.index[id]
	if !ok {
		return Meta{}, false
	}
	delete(s.index, id)
	s.used -= m.Size
	if s.usedByWS[m.WorkspaceID] -= m.Size; s.usedByWS[m.WorkspaceID] <= 0 {
		delete(s.usedByWS, m.WorkspaceID)
	}
	s.cache.remove(id)
	return m, true
}

// dropLocked removes id from the index; a failed file delete is logged and retried by the janitor, never returned.
func (s *Store) dropLocked(id string) {
	m, ok := s.removeIndexLocked(id)
	if !ok {
		return
	}
	if err := s.blobs.Delete(id); err != nil {
		s.opt.Logger.Warn("artifact delete failed; the janitor will retry", "id", id, "err", err)
		s.pending[id] = m.Size
		s.pendingBytes += m.Size
	}
}

// retryPendingLocked repeats the failed deletes; a success frees their bytes from the quota.
func (s *Store) retryPendingLocked() {
	for id, size := range s.pending {
		if err := s.blobs.Delete(id); err != nil {
			s.opt.Logger.Warn("artifact delete retry failed", "id", id, "err", err)
			continue
		}
		delete(s.pending, id)
		s.pendingBytes -= size
	}
}
