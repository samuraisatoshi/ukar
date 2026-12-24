package context_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

type memTrailSessions struct {
	items []ctxdomain.Session
}

func (m memTrailSessions) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	for _, s := range m.items {
		if s.ID == id {
			return s, nil
		}
	}
	return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
}

func (m memTrailSessions) FindActive(_ context.Context, ws string) (*ctxdomain.Session, error) {
	for i := range m.items {
		if m.items[i].WorkspaceID == ws && m.items[i].State != ctxdomain.SessionStateCompleted {
			return &m.items[i], nil
		}
	}
	return nil, nil
}

func (m memTrailSessions) List(_ context.Context, ws string) ([]ctxdomain.Session, error) {
	var out []ctxdomain.Session
	for _, s := range m.items {
		if s.WorkspaceID == ws {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m memTrailSessions) Save(context.Context, ctxdomain.Session) error { return nil }
func (m memTrailSessions) Delete(context.Context, string) error          { return nil }

type memTrailCheckpoints struct {
	items []ctxdomain.Checkpoint
}

func (m memTrailCheckpoints) NextSequence(context.Context, string) (int, error) { return 1, nil }
func (m memTrailCheckpoints) Save(context.Context, ctxdomain.Checkpoint) error  { return nil }
func (m memTrailCheckpoints) ListBySession(_ context.Context, sid string) ([]ctxdomain.Checkpoint, error) {
	var out []ctxdomain.Checkpoint
	for _, c := range m.items {
		if c.SessionID == sid {
			out = append(out, c)
		}
	}
	return out, nil
}

type memTrailNotes struct {
	items []ctxdomain.Note
}

func (m memTrailNotes) Save(context.Context, ctxdomain.Note) error { return nil }
func (m memTrailNotes) Search(_ context.Context, ws, _ string, _ ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	var out []ctxdomain.Note
	for _, n := range m.items {
		if n.WorkspaceID == ws {
			out = append(out, n)
		}
	}
	return out, nil
}

func TestDecisionTrailIsolationAndDefaultSelection(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 19, 0, 0, 0, time.UTC)
	sessions := memTrailSessions{items: []ctxdomain.Session{
		{ID: "s-ukar", WorkspaceID: "ukar", Purpose: "Build TSV", State: ctxdomain.SessionStateCompleted, StartedAt: t0},
		{ID: "s-other", WorkspaceID: "other", Purpose: "Secret", State: ctxdomain.SessionStateCompleted, StartedAt: t0},
	}}
	cps := memTrailCheckpoints{items: []ctxdomain.Checkpoint{
		{ID: "cp-1", SessionID: "s-ukar", Sequence: 1, Content: "cp ok", CreatedAt: t0.Add(time.Minute)},
	}}
	notes := memTrailNotes{items: []ctxdomain.Note{
		{ID: "n-1", WorkspaceID: "ukar", SessionID: "s-ukar", Type: ctxdomain.NoteTypeDecision, Content: "note ok", CreatedAt: t0.Add(30 * time.Second)},
	}}

	// Cross-workspace lookup fails closed with ErrSessionNotFound.
	if _, err := appctx.DecisionTrail(context.Background(), sessions, cps, notes, "ukar", "s-other"); !errors.Is(err, ctxdomain.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound on cross-workspace session, got %v", err)
	}

	// Default selection picks latest session in requested workspace.
	trail, err := appctx.DecisionTrail(context.Background(), sessions, cps, notes, "ukar", "")
	if err != nil {
		t.Fatalf("DecisionTrail default: %v", err)
	}
	if trail.SessionID != "s-ukar" || trail.RowCount != 3 || !strings.Contains(trail.TSV, "note ok") || strings.Contains(trail.TSV, "Secret") {
		t.Fatalf("unexpected trail: %+v", trail)
	}
}
