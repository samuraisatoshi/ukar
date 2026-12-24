package postgres

import (
	"context"
	"log/slog"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// SnapshotDirtyTracker coalesces ICG mutations into snapshot exports
// (CD-ICG-AUTOCOMMIT-DECORATOR). A mutation only marks its (workspace, env)
// pair dirty and wakes the single background worker (Run) — it never
// exports inline, so N mutations landing close together produce one export,
// not N git pushes. A failed export leaves its pair dirty for the next wake
// instead of a separate retry queue.
type SnapshotDirtyTracker struct {
	mu     sync.Mutex
	dirty  map[icg.EnvWorkspace]bool
	signal chan struct{}
	store  icg.Store

	exportMu sync.RWMutex
	exportFn func(ctx context.Context, workspaceID, env string) error
}

func NewSnapshotDirtyTracker(store icg.Store) *SnapshotDirtyTracker {
	return &SnapshotDirtyTracker{dirty: map[icg.EnvWorkspace]bool{}, signal: make(chan struct{}, 1), store: store}
}

// SetExportFn wires the actual export call (Service.ExportSnapshot) once the
// Service exists — deferred because the Service is constructed from the
// already-decorated Store, which in turn needs this tracker (see
// registerICG in cmd/ukar-core/register_icg.go for the exact wiring order).
func (t *SnapshotDirtyTracker) SetExportFn(fn func(ctx context.Context, workspaceID, env string) error) {
	t.exportMu.Lock()
	defer t.exportMu.Unlock()
	t.exportFn = fn
}

// MarkEnv marks a (workspaceID, env) pair dirty and wakes the worker. Never
// blocks the caller on git/export I/O — that only happens later, in the
// worker goroutine.
func (t *SnapshotDirtyTracker) MarkEnv(workspaceID, env string) {
	if workspaceID == "" || env == "" {
		return
	}
	t.mu.Lock()
	t.dirty[icg.EnvWorkspace{WorkspaceID: workspaceID, Env: env}] = true
	t.mu.Unlock()
	t.wake()
}

// MarkAllMapped marks every (workspace, env) pair dirty — used when a global
// catalog (policy/template/entity type/relation type) mutates, since those
// have no env of their own but are duplicated into every env's
// self-contained snapshot.
func (t *SnapshotDirtyTracker) MarkAllMapped(ctx context.Context) {
	pairs, err := t.store.ListEnvWorkspaces(ctx)
	if err != nil {
		slog.Warn("icg: list env workspaces for global-catalog dirty marking failed", "err", err)
		return
	}
	if len(pairs) == 0 {
		return
	}
	t.mu.Lock()
	for _, p := range pairs {
		t.dirty[p] = true
	}
	t.mu.Unlock()
	t.wake()
}

func (t *SnapshotDirtyTracker) wake() {
	select {
	case t.signal <- struct{}{}:
	default: // worker already awake / a wake is already pending — coalesce.
	}
}

// Run is the single background worker; call it exactly once (as its own
// goroutine) at process startup. It blocks until ctx is cancelled.
func (t *SnapshotDirtyTracker) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.signal:
			t.ProcessPending(ctx)
		}
	}
}

// ProcessPending exports every currently-dirty (workspace, env) pair once
// and clears them on success. Exported (not just used by Run) so tests can
// drive it synchronously instead of racing the background goroutine's timing.
func (t *SnapshotDirtyTracker) ProcessPending(ctx context.Context) {
	t.mu.Lock()
	pairs := make([]icg.EnvWorkspace, 0, len(t.dirty))
	for p := range t.dirty {
		pairs = append(pairs, p)
	}
	t.dirty = map[icg.EnvWorkspace]bool{}
	t.mu.Unlock()

	t.exportMu.RLock()
	fn := t.exportFn
	t.exportMu.RUnlock()
	if fn == nil {
		return // not wired yet (startup race) — pairs stay lost only for this
		// tick; the next mutation re-marks them.
	}

	for _, p := range pairs {
		if err := fn(ctx, p.WorkspaceID, p.Env); err != nil {
			slog.Warn("icg: auto-snapshot export failed, will retry on next mutation", "workspace_id", p.WorkspaceID, "env", p.Env, "err", err)
			t.mu.Lock()
			t.dirty[p] = true
			t.mu.Unlock()
		}
	}
}

var _ icg.Store = (*SnapshottingStore)(nil)
var _ icg.PolicyStore = (*SnapshottingPolicyStore)(nil)

// SnapshottingStore decorates icg.Store: every mutating method marks its
// (workspace, env) pair (or every mapped pair, for global catalogs) dirty
// after the real write succeeds, then delegates to the embedded Store for
// everything else.
type SnapshottingStore struct {
	icg.Store
	tracker *SnapshotDirtyTracker
}

func NewSnapshottingStore(inner icg.Store, tracker *SnapshotDirtyTracker) *SnapshottingStore {
	return &SnapshottingStore{Store: inner, tracker: tracker}
}

func (s *SnapshottingStore) UpsertEntityType(ctx context.Context, t icg.EntityType) error {
	if err := s.Store.UpsertEntityType(ctx, t); err != nil {
		return err
	}
	s.tracker.MarkAllMapped(ctx)
	return nil
}

func (s *SnapshottingStore) UpsertRelationType(ctx context.Context, t icg.RelationType) error {
	if err := s.Store.UpsertRelationType(ctx, t); err != nil {
		return err
	}
	s.tracker.MarkAllMapped(ctx)
	return nil
}

func (s *SnapshottingStore) UpsertEntity(ctx context.Context, e icg.Entity) error {
	if err := s.Store.UpsertEntity(ctx, e); err != nil {
		return err
	}
	s.tracker.MarkEnv(e.WorkspaceID, e.Env)
	return nil
}

// UpdateEntityCompliance doesn't carry env in its own signature — look the
// entity back up (now that workspaceID+id uniquely identify it) to mark its
// exact (workspace, env) pair instead of over-marking every pair.
func (s *SnapshottingStore) UpdateEntityCompliance(ctx context.Context, workspaceID, id string, status icg.ComplianceStatus) error {
	if err := s.Store.UpdateEntityCompliance(ctx, workspaceID, id, status); err != nil {
		return err
	}
	if e, err := s.Store.GetEntity(ctx, workspaceID, id); err == nil {
		s.tracker.MarkEnv(e.WorkspaceID, e.Env)
	}
	return nil
}

func (s *SnapshottingStore) UpsertEdge(ctx context.Context, e icg.Edge) error {
	if err := s.Store.UpsertEdge(ctx, e); err != nil {
		return err
	}
	if from, err := s.Store.GetEntity(ctx, e.WorkspaceID, e.FromID); err == nil {
		s.tracker.MarkEnv(from.WorkspaceID, from.Env)
	}
	return nil
}

func (s *SnapshottingStore) UpsertGate(ctx context.Context, g icg.Gate) error {
	if err := s.Store.UpsertGate(ctx, g); err != nil {
		return err
	}
	s.tracker.MarkEnv(g.WorkspaceID, g.Env)
	return nil
}

func (s *SnapshottingStore) UpsertSessionMarker(ctx context.Context, m icg.SessionMarker) error {
	if err := s.Store.UpsertSessionMarker(ctx, m); err != nil {
		return err
	}
	s.tracker.MarkEnv(m.WorkspaceID, m.Env)
	return nil
}

func (s *SnapshottingStore) InsertComplianceRun(ctx context.Context, r icg.ComplianceRun) error {
	if err := s.Store.InsertComplianceRun(ctx, r); err != nil {
		return err
	}
	s.tracker.MarkEnv(r.WorkspaceID, r.Env)
	return nil
}

func (s *SnapshottingStore) UpsertAssessment(ctx context.Context, a icg.Assessment) error {
	if err := s.Store.UpsertAssessment(ctx, a); err != nil {
		return err
	}
	s.tracker.MarkEnv(a.WorkspaceID, a.Env)
	return nil
}

func (s *SnapshottingStore) UpsertTemplate(ctx context.Context, t icg.Template) error {
	if err := s.Store.UpsertTemplate(ctx, t); err != nil {
		return err
	}
	s.tracker.MarkAllMapped(ctx)
	return nil
}

// SnapshottingPolicyStore decorates icg.PolicyStore the same way — policies
// are a global catalog, so both mutating methods mark every mapped pair dirty.
type SnapshottingPolicyStore struct {
	icg.PolicyStore
	tracker *SnapshotDirtyTracker
}

func NewSnapshottingPolicyStore(inner icg.PolicyStore, tracker *SnapshotDirtyTracker) *SnapshottingPolicyStore {
	return &SnapshottingPolicyStore{PolicyStore: inner, tracker: tracker}
}

func (s *SnapshottingPolicyStore) AddPolicy(ctx context.Context, p icg.Policy) error {
	if err := s.PolicyStore.AddPolicy(ctx, p); err != nil {
		return err
	}
	s.tracker.MarkAllMapped(ctx)
	return nil
}

func (s *SnapshottingPolicyStore) DeactivatePolicy(ctx context.Context, id string) error {
	if err := s.PolicyStore.DeactivatePolicy(ctx, id); err != nil {
		return err
	}
	s.tracker.MarkAllMapped(ctx)
	return nil
}
