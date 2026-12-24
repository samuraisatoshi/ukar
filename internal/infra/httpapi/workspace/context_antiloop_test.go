package wshttp

import (
	"bytes"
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

type stubAttemptRepo struct{ items []ctxdomain.FailedAttempt }

func (r *stubAttemptRepo) Save(_ context.Context, a ctxdomain.FailedAttempt) error {
	r.items = append([]ctxdomain.FailedAttempt{a}, r.items...)
	return nil
}
func (r *stubAttemptRepo) CountByFingerprint(_ context.Context, ws, card, session, fp string) (int, error) {
	n := 0
	for _, a := range r.items {
		if a.WorkspaceID != ws || a.ErrorFingerprint != fp {
			continue
		}
		if card != "" {
			if a.CardID == card {
				n++
			}
			continue
		}
		if a.CardID != "" {
			continue
		}
		if session != "" {
			if a.SessionID == session {
				n++
			}
			continue
		}
		if a.SessionID == "" {
			n++
		}
	}
	return n, nil
}
func (r *stubAttemptRepo) ListRecent(_ context.Context, ws string, f ctxdomain.FailedAttemptFilter) ([]ctxdomain.FailedAttempt, error) {
	var out []ctxdomain.FailedAttempt
	for _, a := range r.items {
		if a.WorkspaceID == ws && (f.CardID == "" || a.CardID == f.CardID) {
			out = append(out, a)
		}
	}
	return out, nil
}

type stubSessionRepo struct{ items map[string]ctxdomain.Session }

func (r *stubSessionRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	s, ok := r.items[id]
	if !ok {
		return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
	}
	return s, nil
}
func (r *stubSessionRepo) FindActive(_ context.Context, ws string) (*ctxdomain.Session, error) {
	for _, s := range r.items {
		if s.WorkspaceID == ws && s.State != ctxdomain.SessionStateCompleted {
			cp := s
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *stubSessionRepo) List(_ context.Context, _ string) ([]ctxdomain.Session, error) {
	return nil, nil
}
func (r *stubSessionRepo) Save(_ context.Context, s ctxdomain.Session) error {
	r.items[s.ID] = s
	return nil
}
func (r *stubSessionRepo) Delete(_ context.Context, id string) error {
	delete(r.items, id)
	return nil
}

type stubCheckpointRepo struct{}

func (stubCheckpointRepo) NextSequence(context.Context, string) (int, error) { return 1, nil }
func (stubCheckpointRepo) Save(context.Context, ctxdomain.Checkpoint) error  { return nil }
func (stubCheckpointRepo) ListBySession(context.Context, string) ([]ctxdomain.Checkpoint, error) {
	return []ctxdomain.Checkpoint{{Sequence: 1, CurrentAction: "Verify HTTP", PlanState: "phase 2"}}, nil
}

type stubNoteRepo struct{}

func (stubNoteRepo) Save(context.Context, ctxdomain.Note) error { return nil }
func (stubNoteRepo) Search(_ context.Context, ws, _ string, _ ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	return []ctxdomain.Note{{WorkspaceID: ws, SessionID: "ses-1", Type: ctxdomain.NoteTypeDecision, Content: "Use normalized fingerprint", CreatedAt: time.Now().UTC()}}, nil
}

func newAntiloopMux() *http.ServeMux {
	now := time.Now().UTC()
	sessions := &stubSessionRepo{items: map[string]ctxdomain.Session{
		"ses-1":     ctxdomain.ReconstituteSession("ses-1", "ukar", "Ship anti-loop", ctxdomain.SessionStateWip, "agent", ctxdomain.SessionTypeCardWork, "", now, nil, "", ""),
		"ses-other": ctxdomain.ReconstituteSession("ses-other", "other-ws", "Foreign", ctxdomain.SessionStateWip, "agent", ctxdomain.SessionTypeCardWork, "", now, nil, "", ""),
	}}
	svc := appctx.NewFailedAttemptService(&stubAttemptRepo{}, sessions, stubCheckpointRepo{}, stubNoteRepo{})
	h := NewContextHandlers(nil, nil, WithFailedAttemptService(svc))
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func postJSON(mux *http.ServeMux, path string, body string, wsHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestContextAntiloopHandlers(t *testing.T) {
	mux := newAntiloopMux()

	// Missing required fields -> 400.
	if rec := postJSON(mux, "/tools/context.failed-attempt-record", `{"workspace_id":"ukar"}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing fields code = %d, want 400", rec.Code)
	}
	if rec := postJSON(mux, "/tools/context.compact-resume", `{}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing workspace code = %d, want 400", rec.Code)
	}

	// 1st attempt -> loop_detected false.
	r1 := postJSON(mux, "/tools/context.failed-attempt-record", `{"workspace_id":"ukar","card_id":"CD-2","approach":"Retry old flag","error_summary":"unknown flag"}`, "")
	if r1.Code != http.StatusOK {
		t.Fatalf("first record code = %d body=%s", r1.Code, r1.Body.String())
	}
	var res1 ctxdomain.AttemptRecordResult
	if err := json.Unmarshal(r1.Body.Bytes(), &res1); err != nil {
		t.Fatal(err)
	}
	if res1.LoopDetected || res1.RepeatCount != 1 {
		t.Fatalf("unexpected first result: %+v", res1)
	}

	// 2nd identical attempt (camelCase + header fallback) -> loop_detected true.
	r2 := postJSON(mux, "/tools/context.failed-attempt-record", `{"cardId":"CD-2","approach":"  retry OLD flag ","errorSummary":"UNKNOWN   flag"}`, "ukar")
	if r2.Code != http.StatusOK {
		t.Fatalf("second record code = %d body=%s", r2.Code, r2.Body.String())
	}
	var res2 ctxdomain.AttemptRecordResult
	if err := json.Unmarshal(r2.Body.Bytes(), &res2); err != nil {
		t.Fatal(err)
	}
	if !res2.LoopDetected || res2.RepeatCount != 2 || res2.Warning == "" {
		t.Fatalf("expected loop detected: %+v", res2)
	}

	// Cross-workspace session lookup -> 404.
	rForeign := postJSON(mux, "/tools/context.compact-resume", `{"workspace_id":"ukar","session_id":"ses-other"}`, "")
	if rForeign.Code != http.StatusNotFound {
		t.Fatalf("foreign session code = %d, want 404", rForeign.Code)
	}

	// Valid compact resume -> <= 400 tokens with dead end summary.
	rResume := postJSON(mux, "/tools/context.compact-resume", `{"workspace_id":"ukar","session_id":"ses-1","card_id":"CD-2"}`, "")
	if rResume.Code != http.StatusOK {
		t.Fatalf("resume code = %d body=%s", rResume.Code, rResume.Body.String())
	}
	var pkt ctxdomain.CompactResumePacket
	if err := json.Unmarshal(rResume.Body.Bytes(), &pkt); err != nil {
		t.Fatal(err)
	}
	if pkt.TokenEstimate > ctxdomain.MaxCompactResumeTokens {
		t.Fatalf("token_estimate = %d > %d", pkt.TokenEstimate, ctxdomain.MaxCompactResumeTokens)
	}
	if len(pkt.DeadEnds) != 1 || pkt.DeadEnds[0].Count != 2 || !strings.Contains(pkt.Summary, "DO_NOT_REPEAT:") {
		t.Fatalf("unexpected resume packet: %+v", pkt)
	}

	// X-Ukar-Workspace header overrides conflicting workspace_id in body.
	rOverride := postJSON(mux, "/tools/context.failed-attempt-record", `{"workspace_id":"other-ws","card_id":"CD-HDR","approach":"Test header","error_summary":"err"}`, "ukar")
	if rOverride.Code != http.StatusOK {
		t.Fatalf("header override code = %d body=%s", rOverride.Code, rOverride.Body.String())
	}
	var overrideRes ctxdomain.AttemptRecordResult
	if err := json.Unmarshal(rOverride.Body.Bytes(), &overrideRes); err != nil {
		t.Fatal(err)
	}
	if overrideRes.Attempt.WorkspaceID != "ukar" {
		t.Fatalf("expected header workspace 'ukar', got %q", overrideRes.Attempt.WorkspaceID)
	}
}

func TestContextAntiloopNilServiceReturns503(t *testing.T) {
	h := NewContextHandlers(nil, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	if rec := postJSON(mux, "/tools/context.failed-attempt-record", `{"workspace_id":"ukar","approach":"a","error_summary":"e"}`, ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil service record code = %d, want 503", rec.Code)
	}
	if rec := postJSON(mux, "/tools/context.compact-resume", `{"workspace_id":"ukar"}`, ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil service resume code = %d, want 503", rec.Code)
	}
}
