package context

import (
	"context"
	"errors"
	"testing"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// stubSessionRepo is an in-memory SessionRepository for app-layer tests.
type stubSessionRepo struct {
	found map[string]ctxdomain.Session
}

func (r *stubSessionRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	if s, ok := r.found[id]; ok {
		return s, nil
	}
	return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
}
func (r *stubSessionRepo) FindActive(context.Context, string) (*ctxdomain.Session, error) {
	return nil, nil
}
func (r *stubSessionRepo) List(context.Context, string) ([]ctxdomain.Session, error) {
	return nil, nil
}
func (r *stubSessionRepo) Save(context.Context, ctxdomain.Session) error { return nil }
func (r *stubSessionRepo) Delete(context.Context, string) error          { return nil }

// stubCheckpointRepo records saved checkpoints and reports how often it was hit.
type stubCheckpointRepo struct {
	saved    []ctxdomain.Checkpoint
	nextHits int
}

func (r *stubCheckpointRepo) NextSequence(context.Context, string) (int, error) {
	r.nextHits++
	return len(r.saved) + 1, nil
}
func (r *stubCheckpointRepo) Save(_ context.Context, cp ctxdomain.Checkpoint) error {
	r.saved = append(r.saved, cp)
	return nil
}
func (r *stubCheckpointRepo) ListBySession(context.Context, string) ([]ctxdomain.Checkpoint, error) {
	return r.saved, nil
}

func newTestSession(t *testing.T) ctxdomain.Session {
	t.Helper()
	s, err := ctxdomain.NewSession("WS-TEST", "test purpose", "agent", ctxdomain.SessionTypeCardWork, "default")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return s
}

// TestSaveCheckpoint_ExistingSession is the happy path: a checkpoint is
// persisted with an auto-incremented sequence for a session that exists.
func TestSaveCheckpoint_ExistingSession(t *testing.T) {
	sess := newTestSession(t)
	sessions := &stubSessionRepo{found: map[string]ctxdomain.Session{sess.ID: sess}}
	checkpoints := &stubCheckpointRepo{}
	svc := NewSessionService(sessions, checkpoints)

	cp, err := svc.SaveCheckpoint(context.Background(), sess.ID, "state snapshot", "action", "plan")
	if err != nil {
		t.Fatalf("SaveCheckpoint: unexpected error: %v", err)
	}
	if cp.Sequence != 1 {
		t.Errorf("sequence = %d, want 1", cp.Sequence)
	}
	if len(checkpoints.saved) != 1 {
		t.Errorf("saved checkpoints = %d, want 1", len(checkpoints.saved))
	}
}

// TestSaveCheckpoint_MissingSession is the regression for CD-1142: a checkpoint
// for a nonexistent session must fail with ErrSessionNotFound (mapped to HTTP
// 404 by the handler) and must never reach the checkpoint repo, where the FK
// violation used to surface as a raw HTTP 500.
func TestSaveCheckpoint_MissingSession(t *testing.T) {
	sessions := &stubSessionRepo{found: map[string]ctxdomain.Session{}}
	checkpoints := &stubCheckpointRepo{}
	svc := NewSessionService(sessions, checkpoints)

	_, err := svc.SaveCheckpoint(context.Background(), "nonexistent-session", "content", "", "")
	if err == nil {
		t.Fatal("SaveCheckpoint: expected error for missing session, got nil")
	}
	if !errors.Is(err, ctxdomain.ErrSessionNotFound) {
		t.Errorf("error = %v, want ErrSessionNotFound", err)
	}
	if checkpoints.nextHits != 0 || len(checkpoints.saved) != 0 {
		t.Errorf("checkpoint repo touched (nextHits=%d saved=%d), want no interaction",
			checkpoints.nextHits, len(checkpoints.saved))
	}
}
