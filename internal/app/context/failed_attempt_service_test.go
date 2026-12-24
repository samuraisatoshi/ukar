package context

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

type memFailedAttemptRepo struct {
	items []ctxdomain.FailedAttempt
}

func (r *memFailedAttemptRepo) Save(_ context.Context, a ctxdomain.FailedAttempt) error {
	r.items = append([]ctxdomain.FailedAttempt{a}, r.items...)
	return nil
}

func (r *memFailedAttemptRepo) CountByFingerprint(_ context.Context, workspaceID, cardID, sessionID, fingerprint string) (int, error) {
	n := 0
	for _, a := range r.items {
		if a.WorkspaceID != workspaceID || a.ErrorFingerprint != fingerprint {
			continue
		}
		if cardID != "" {
			if a.CardID == cardID {
				n++
			}
			continue
		}
		if a.CardID != "" {
			continue
		}
		if sessionID != "" {
			if a.SessionID == sessionID {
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

func (r *memFailedAttemptRepo) ListRecent(_ context.Context, workspaceID string, filter ctxdomain.FailedAttemptFilter) ([]ctxdomain.FailedAttempt, error) {
	var out []ctxdomain.FailedAttempt
	for _, a := range r.items {
		if a.WorkspaceID != workspaceID {
			continue
		}
		if filter.CardID != "" {
			if a.CardID != filter.CardID {
				continue
			}
		} else if filter.SessionID != "" && a.SessionID != filter.SessionID {
			continue
		}
		if filter.TaskID != "" && a.TaskID != filter.TaskID {
			continue
		}
		out = append(out, a)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, nil
}

type memNoteRepo struct {
	notes []ctxdomain.Note
}

func (r *memNoteRepo) Save(_ context.Context, n ctxdomain.Note) error {
	r.notes = append(r.notes, n)
	return nil
}

func (r *memNoteRepo) Search(_ context.Context, workspaceID, query string, _ ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	var out []ctxdomain.Note
	for _, n := range r.notes {
		if n.WorkspaceID == workspaceID && strings.Contains(strings.ToLower(n.Content), strings.ToLower(query)) {
			out = append(out, n)
		}
	}
	return out, nil
}

type memSessionRepo struct {
	byID map[string]ctxdomain.Session
}

func (r *memSessionRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	s, ok := r.byID[id]
	if !ok {
		return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
	}
	return s, nil
}

func (r *memSessionRepo) FindActive(_ context.Context, workspaceID string) (*ctxdomain.Session, error) {
	for _, s := range r.byID {
		if s.WorkspaceID == workspaceID && s.State != ctxdomain.SessionStateCompleted {
			cp := s
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *memSessionRepo) List(_ context.Context, workspaceID string) ([]ctxdomain.Session, error) {
	var out []ctxdomain.Session
	for _, s := range r.byID {
		if s.WorkspaceID == workspaceID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *memSessionRepo) Save(_ context.Context, s ctxdomain.Session) error {
	r.byID[s.ID] = s
	return nil
}

func (r *memSessionRepo) Delete(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}

type memCheckpointRepo struct {
	bySession map[string][]ctxdomain.Checkpoint
}

func (r *memCheckpointRepo) NextSequence(_ context.Context, sessionID string) (int, error) {
	return len(r.bySession[sessionID]) + 1, nil
}

func (r *memCheckpointRepo) Save(_ context.Context, cp ctxdomain.Checkpoint) error {
	r.bySession[cp.SessionID] = append(r.bySession[cp.SessionID], cp)
	return nil
}

func (r *memCheckpointRepo) ListBySession(_ context.Context, sessionID string) ([]ctxdomain.Checkpoint, error) {
	return r.bySession[sessionID], nil
}

func newTestFailedAttemptService(t *testing.T) (*FailedAttemptService, *memSessionRepo, *memCheckpointRepo, *memNoteRepo, *memFailedAttemptRepo) {
	t.Helper()
	sessions := &memSessionRepo{byID: make(map[string]ctxdomain.Session)}
	checkpoints := &memCheckpointRepo{bySession: make(map[string][]ctxdomain.Checkpoint)}
	notes := &memNoteRepo{}
	attempts := &memFailedAttemptRepo{}
	return NewFailedAttemptService(attempts, sessions, checkpoints, notes), sessions, checkpoints, notes, attempts
}

func TestRecordFailedAttemptLoopDetectionAndIsolation(t *testing.T) {
	svc, _, _, _, _ := newTestFailedAttemptService(t)
	ctx := context.Background()

	first, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-1",
		CardID:       "CD-1",
		Approach:     "Run old script",
		ErrorSummary: "exit status 1",
	})
	if err != nil {
		t.Fatalf("first record failed: %v", err)
	}
	if first.RepeatCount != 1 || first.LoopDetected || first.Warning != "" {
		t.Fatalf("unexpected first result: %+v", first)
	}

	second, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-2",
		CardID:       "CD-1",
		Approach:     "  run   OLD script ",
		ErrorSummary: "EXIT   STATUS 1",
	})
	if err != nil {
		t.Fatalf("second record failed: %v", err)
	}
	if second.RepeatCount != 2 || !second.LoopDetected || second.Warning == "" {
		t.Fatalf("expected loop detected on repeat: %+v", second)
	}

	otherCard, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-1",
		CardID:       "CD-2",
		Approach:     "Run old script",
		ErrorSummary: "exit status 1",
	})
	if err != nil {
		t.Fatalf("other card record failed: %v", err)
	}
	if otherCard.RepeatCount != 1 || otherCard.LoopDetected {
		t.Fatalf("expected card isolation, got: %+v", otherCard)
	}
}

func TestRecordFailedAttemptCardlessSessionIsolation(t *testing.T) {
	svc, _, _, _, _ := newTestFailedAttemptService(t)
	ctx := context.Background()

	sesA1, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-A",
		Approach:     "Call stale endpoint",
		ErrorSummary: "404 not found",
	})
	if err != nil {
		t.Fatalf("ses-A first record failed: %v", err)
	}
	if sesA1.RepeatCount != 1 || sesA1.LoopDetected {
		t.Fatalf("unexpected ses-A first result: %+v", sesA1)
	}

	sesB1, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-B",
		Approach:     "Call stale endpoint",
		ErrorSummary: "404 not found",
	})
	if err != nil {
		t.Fatalf("ses-B first record failed: %v", err)
	}
	if sesB1.RepeatCount != 1 || sesB1.LoopDetected {
		t.Fatalf("expected cardless session isolation between ses-A and ses-B, got: %+v", sesB1)
	}

	sesA2, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		SessionID:    "ses-A",
		Approach:     "call stale endpoint",
		ErrorSummary: "404  not found",
	})
	if err != nil {
		t.Fatalf("ses-A second record failed: %v", err)
	}
	if sesA2.RepeatCount != 2 || !sesA2.LoopDetected || sesA2.Warning == "" {
		t.Fatalf("expected loop detected within ses-A, got: %+v", sesA2)
	}
}

func TestBuildCompactResumeCrossWorkspaceAndSessionless(t *testing.T) {
	svc, sessions, checkpoints, notes, _ := newTestFailedAttemptService(t)
	ctx := context.Background()
	now := time.Now().UTC()

	foreignSess := ctxdomain.ReconstituteSession("ses-foreign", "other-ws", "secret", ctxdomain.SessionStateWip, "a", ctxdomain.SessionTypeCardWork, "", now, nil, "", "")
	if err := sessions.Save(ctx, foreignSess); err != nil {
		t.Fatalf("save foreign session: %v", err)
	}

	_, err := svc.BuildCompactResume(ctx, CompactResumeInput{
		WorkspaceID: "ukar",
		SessionID:   "ses-foreign",
	})
	if !errors.Is(err, ctxdomain.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound on cross-workspace lookup, got %v", err)
	}

	if err := notes.Save(ctx, ctxdomain.Note{
		WorkspaceID: "ukar",
		SessionID:   "old-ses",
		Type:        ctxdomain.NoteTypeDecision,
		Content:     "Keep compact packet under 400 tokens",
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("save note: %v", err)
	}
	if _, err := svc.RecordFailedAttempt(ctx, RecordFailedAttemptInput{
		WorkspaceID:  "ukar",
		CardID:       "CD-ANTILOOP-01",
		Approach:     "Edit unindexed query",
		ErrorSummary: "seq scan timeout",
	}); err != nil {
		t.Fatalf("record attempt: %v", err)
	}

	pkt, err := svc.BuildCompactResume(ctx, CompactResumeInput{
		WorkspaceID: "ukar",
		CardID:      "CD-ANTILOOP-01",
	})
	if err != nil {
		t.Fatalf("sessionless resume failed: %v", err)
	}
	if pkt.TokenEstimate > ctxdomain.MaxCompactResumeTokens {
		t.Fatalf("token_estimate = %d > %d", pkt.TokenEstimate, ctxdomain.MaxCompactResumeTokens)
	}
	if len(pkt.DeadEnds) != 1 || len(pkt.Decisions) != 1 {
		t.Fatalf("expected 1 dead end and 1 decision, got %+v", pkt)
	}

	// Verify active session path includes latest checkpoint.
	localSess := ctxdomain.ReconstituteSession("ses-local", "ukar", "Build ledger", ctxdomain.SessionStateWip, "a", ctxdomain.SessionTypeCardWork, "", now, nil, "", "")
	_ = sessions.Save(ctx, localSess)
	_ = checkpoints.Save(ctx, ctxdomain.Checkpoint{
		ID: "cp-1", SessionID: "ses-local", Sequence: 1,
		Content: "saved", CurrentAction: "Run tests", PlanState: "almost done", CreatedAt: now,
	})
	activePkt, err := svc.BuildCompactResume(ctx, CompactResumeInput{
		WorkspaceID: "ukar",
		CardID:      "CD-ANTILOOP-01",
	})
	if err != nil {
		t.Fatalf("active resume failed: %v", err)
	}
	if activePkt.SessionID != "ses-local" || activePkt.LastAction != "Run tests" {
		t.Fatalf("unexpected active packet: %+v", activePkt)
	}
}
