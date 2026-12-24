package wshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

type stubTrailSessRepo struct{ items []ctxdomain.Session }

func (s stubTrailSessRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	for _, it := range s.items {
		if it.ID == id {
			return it, nil
		}
	}
	return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
}
func (s stubTrailSessRepo) FindActive(_ context.Context, ws string) (*ctxdomain.Session, error) {
	for i := range s.items {
		if s.items[i].WorkspaceID == ws && s.items[i].State != ctxdomain.SessionStateCompleted {
			return &s.items[i], nil
		}
	}
	return nil, nil
}
func (s stubTrailSessRepo) List(_ context.Context, ws string) ([]ctxdomain.Session, error) {
	var out []ctxdomain.Session
	for _, it := range s.items {
		if it.WorkspaceID == ws {
			out = append(out, it)
		}
	}
	return out, nil
}
func (s stubTrailSessRepo) Save(context.Context, ctxdomain.Session) error { return nil }
func (s stubTrailSessRepo) Delete(context.Context, string) error          { return nil }

type stubTrailCPRepo struct{}

func (stubTrailCPRepo) NextSequence(context.Context, string) (int, error) { return 1, nil }
func (stubTrailCPRepo) Save(context.Context, ctxdomain.Checkpoint) error  { return nil }
func (stubTrailCPRepo) ListBySession(context.Context, string) ([]ctxdomain.Checkpoint, error) {
	return nil, nil
}

type stubTrailNoteRepo struct{ items []ctxdomain.Note }

func (s stubTrailNoteRepo) Save(context.Context, ctxdomain.Note) error { return nil }
func (s stubTrailNoteRepo) Search(_ context.Context, ws, _ string, _ ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	var out []ctxdomain.Note
	for _, it := range s.items {
		if it.WorkspaceID == ws {
			out = append(out, it)
		}
	}
	return out, nil
}

func TestHandleDecisionTrailReport(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 19, 30, 0, 0, time.UTC)
	sessRepo := stubTrailSessRepo{items: []ctxdomain.Session{
		{ID: "s-1", WorkspaceID: "ukar", Purpose: "Ship v1.3.0", State: ctxdomain.SessionStateCompleted, StartedAt: t0},
	}}
	noteRepo := stubTrailNoteRepo{items: []ctxdomain.Note{
		{ID: "n-1", WorkspaceID: "ukar", SessionID: "s-1", Type: ctxdomain.NoteTypeDecision, Content: "Use TSV", CreatedAt: t0.Add(time.Minute)},
	}}
	h := NewContextHandlers(appctx.NewSessionService(sessRepo, stubTrailCPRepo{}), appctx.NewNoteService(noteRepo, nil))
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/context.decision-trail-report", strings.NewReader(`{"session_id":"s-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "ukar")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var trail ctxdomain.DecisionTrail
	if err := json.Unmarshal(rec.Body.Bytes(), &trail); err != nil {
		t.Fatal(err)
	}
	if trail.RowCount != 2 || !strings.HasPrefix(trail.TSV, ctxdomain.DecisionTrailHeader+"\n") || !strings.Contains(trail.TSV, "Use TSV") {
		t.Fatalf("unexpected trail: %+v", trail)
	}

	// Cross-workspace lookup returns 404.
	badReq := httptest.NewRequest(http.MethodPost, "/tools/context.decision-trail-report", strings.NewReader(`{"session_id":"s-1"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-Ukar-Workspace", "other")
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace status = %d, want 404", badRec.Code)
	}

	// Nil services fail cleanly with 503 instead of panicking.
	nilH := NewContextHandlers(nil, nil)
	nilMux := http.NewServeMux()
	nilH.Register(nilMux)
	nilReq := httptest.NewRequest(http.MethodPost, "/tools/context.decision-trail-report", strings.NewReader(`{"workspace_id":"ukar"}`))
	nilReq.Header.Set("Content-Type", "application/json")
	nilRec := httptest.NewRecorder()
	nilMux.ServeHTTP(nilRec, nilReq)
	if nilRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil service status = %d, want 503", nilRec.Code)
	}
}
