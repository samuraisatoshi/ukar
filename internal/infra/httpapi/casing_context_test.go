// Package httpapi_test — snake_case serialisation tests for context/session domain (CD-712).
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// ── Session ───────────────────────────────────────────────────────────────────

func TestSessionCasingSnakeCase(t *testing.T) {
	sess := ctxdomain.Session{
		ID:           "UKAR--20250614_120000_000-card-work-DEFAULT-open",
		WorkspaceID:  "ws-1",
		Purpose:      "implement feature",
		State:        ctxdomain.SessionStateWip,
		AgentName:    "claude",
		SessionType:  ctxdomain.SessionTypeCardWork,
		WhereBinding: "default",
		StartedAt:    time.Now(),
	}
	m := mustMarshal(t, sess)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "purpose")
	assertKey(t, m, "state")
	assertKey(t, m, "agent_name")
	assertKey(t, m, "session_type")
	assertKey(t, m, "where_binding")
	assertKey(t, m, "started_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "Purpose")
	refuseKey(t, m, "State")
	refuseKey(t, m, "AgentName")
	refuseKey(t, m, "SessionType")
	refuseKey(t, m, "WhereBinding")
	refuseKey(t, m, "StartedAt")
}

// ── Checkpoint ────────────────────────────────────────────────────────────────

func TestCheckpointCasingSnakeCase(t *testing.T) {
	cp := ctxdomain.Checkpoint{
		ID:            "sess-001--cp-1",
		SessionID:     "sess-001",
		Sequence:      1,
		Content:       "context block",
		CurrentAction: "implement",
		PlanState:     "halfway",
		CreatedAt:     time.Now(),
	}
	m := mustMarshal(t, cp)

	assertKey(t, m, "id")
	assertKey(t, m, "session_id")
	assertKey(t, m, "sequence")
	assertKey(t, m, "content")
	assertKey(t, m, "current_action")
	assertKey(t, m, "plan_state")
	assertKey(t, m, "created_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "SessionID")
	refuseKey(t, m, "Sequence")
	refuseKey(t, m, "Content")
	refuseKey(t, m, "CurrentAction")
	refuseKey(t, m, "PlanState")
	refuseKey(t, m, "CreatedAt")
}

// ── Note ──────────────────────────────────────────────────────────────────────

func TestNoteCasingSnakeCase(t *testing.T) {
	n := ctxdomain.Note{
		ID:          "note-uuid",
		WorkspaceID: "ws-1",
		SessionID:   "sess-001",
		Content:     "found a bug",
		Type:        ctxdomain.NoteTypeDiscovery,
		Tags:        []string{"bug", "auth"},
		CreatedAt:   time.Now(),
	}
	m := mustMarshal(t, n)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "session_id")
	assertKey(t, m, "content")
	assertKey(t, m, "type")
	assertKey(t, m, "tags")
	assertKey(t, m, "created_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "SessionID")
	refuseKey(t, m, "Content")
	refuseKey(t, m, "Type")
	refuseKey(t, m, "Tags")
	refuseKey(t, m, "CreatedAt")
}

// ── QAItem ────────────────────────────────────────────────────────────────────

func TestQAItemCasingSnakeCase(t *testing.T) {
	item := sessionqa.QAItem{
		ID:          42,
		Channel:     "ch-1",
		EntryID:     "Q001-auth",
		Question:    "what is the token TTL?",
		Answer:      "24h",
		Decision:    "use 1h",
		Status:      "decided",
		TargetAgent: "claude",
		AskedBy:     "agent-A",
		AnsweredBy:  "agent-B",
		DecidedBy:   "agent-C",
		FileRefs:    []string{"main.go"},
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	m := mustMarshal(t, item)

	assertKey(t, m, "id")
	assertKey(t, m, "channel")
	assertKey(t, m, "entry_id")
	assertKey(t, m, "question")
	assertKey(t, m, "answer")
	assertKey(t, m, "decision")
	assertKey(t, m, "status")
	assertKey(t, m, "target_agent")
	assertKey(t, m, "asked_by")
	assertKey(t, m, "answered_by")
	assertKey(t, m, "decided_by")
	assertKey(t, m, "file_refs")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Channel")
	refuseKey(t, m, "EntryID")
	refuseKey(t, m, "Question")
	refuseKey(t, m, "TargetAgent")
	refuseKey(t, m, "AskedBy")
	refuseKey(t, m, "AnsweredBy")
	refuseKey(t, m, "DecidedBy")
	refuseKey(t, m, "FileRefs")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
}

// ── fakeSessionRepo stubs SessionRepository for in-memory tests ───────────────

type fakeSessionRepo struct {
	saved []ctxdomain.Session
}

func (r *fakeSessionRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	for _, s := range r.saved {
		if s.ID == id {
			return s, nil
		}
	}
	return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
}

func (r *fakeSessionRepo) FindActive(_ context.Context, _ string) (*ctxdomain.Session, error) {
	return nil, nil // always nil so StartSession creates a new one
}

func (r *fakeSessionRepo) List(_ context.Context, _ string) ([]ctxdomain.Session, error) {
	return r.saved, nil
}

func (r *fakeSessionRepo) Save(_ context.Context, s ctxdomain.Session) error {
	r.saved = append(r.saved, s)
	return nil
}

func (r *fakeSessionRepo) Delete(_ context.Context, _ string) error { return nil }

// fakeCheckpointRepo stubs CheckpointRepository.
type fakeCheckpointRepo struct{}

func (fakeCheckpointRepo) NextSequence(_ context.Context, _ string) (int, error) { return 1, nil }
func (fakeCheckpointRepo) Save(_ context.Context, _ ctxdomain.Checkpoint) error  { return nil }
func (fakeCheckpointRepo) ListBySession(_ context.Context, _ string) ([]ctxdomain.Checkpoint, error) {
	return nil, nil
}

// fakeNoteRepo stubs NoteRepository.
type fakeNoteRepo struct{}

func (fakeNoteRepo) Save(_ context.Context, _ ctxdomain.Note) error { return nil }
func (fakeNoteRepo) Search(_ context.Context, _, _ string, _ ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	return nil, nil
}

// fakeTodoRepo stubs TodoRepository.
type fakeTodoRepo struct{}

func (fakeTodoRepo) Save(_ context.Context, _ ctxdomain.Todo) error { return nil }
func (fakeTodoRepo) List(_ context.Context, _ string, _ *ctxdomain.TodoStatus) ([]ctxdomain.Todo, error) {
	return nil, nil
}
func (fakeTodoRepo) Complete(_ context.Context, _ string) error { return nil }

// ── HTTP endpoint integration: context.session-start ─────────────────────────

func TestSessionStartHTTPCasing(t *testing.T) {
	sessRepo := &fakeSessionRepo{}
	cpRepo := fakeCheckpointRepo{}
	noteRepo := fakeNoteRepo{}

	sessSvc := appctx.NewSessionService(sessRepo, cpRepo)
	noteSvc := appctx.NewNoteService(noteRepo, fakeTodoRepo{})
	h := wshttp.NewContextHandlers(sessSvc, noteSvc)

	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"workspaceId":"ws-1","purpose":"test casing","agentName":"claude","sessionType":"card-work","whereBinding":"main"}`
	resp, err := http.Post(srv.URL+"/tools/context.session-start", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "purpose")
	assertKey(t, m, "state")
	assertKey(t, m, "agent_name")
	assertKey(t, m, "session_type")
	assertKey(t, m, "where_binding")
	assertKey(t, m, "started_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "State")
	refuseKey(t, m, "AgentName")
	refuseKey(t, m, "SessionType")
	refuseKey(t, m, "WhereBinding")
	refuseKey(t, m, "StartedAt")
}

// ── HTTP endpoint integration: checkpoint ─────────────────────────────────────

func TestCheckpointHTTPCasing(t *testing.T) {
	sessRepo := &fakeSessionRepo{}
	cpRepo := fakeCheckpointRepo{}
	noteRepo := fakeNoteRepo{}

	// seed a session in wip state
	sess := ctxdomain.Session{
		ID:           "sess-cp-test",
		WorkspaceID:  "ws-1",
		Purpose:      "test",
		State:        ctxdomain.SessionStateWip,
		SessionType:  ctxdomain.SessionTypeCardWork,
		WhereBinding: "default",
		StartedAt:    time.Now(),
	}
	_ = sessRepo.Save(context.Background(), sess)

	sessSvc := appctx.NewSessionService(sessRepo, cpRepo)
	noteSvc := appctx.NewNoteService(noteRepo, fakeTodoRepo{})
	h := wshttp.NewContextHandlers(sessSvc, noteSvc)

	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"sessionId":"sess-cp-test","content":"my context","currentAction":"implement","planState":"mid"}`
	resp, err := http.Post(srv.URL+"/tools/context.checkpoint", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, m, "id")
	assertKey(t, m, "session_id")
	assertKey(t, m, "sequence")
	assertKey(t, m, "content")
	assertKey(t, m, "current_action")
	assertKey(t, m, "plan_state")
	assertKey(t, m, "created_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "SessionID")
	refuseKey(t, m, "Sequence")
	refuseKey(t, m, "Content")
	refuseKey(t, m, "CurrentAction")
	refuseKey(t, m, "PlanState")
	refuseKey(t, m, "CreatedAt")
}
