package context

import (
	"context"
	"fmt"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// SessionService orchestrates session and checkpoint use cases.
type SessionService struct {
	sessions    ctxdomain.SessionRepository
	checkpoints ctxdomain.CheckpointRepository
	onFinish    func(context.Context, ctxdomain.Session)
}

// NewSessionService constructs a SessionService with required repositories.
func NewSessionService(sessions ctxdomain.SessionRepository, checkpoints ctxdomain.CheckpointRepository) *SessionService {
	return &SessionService{sessions: sessions, checkpoints: checkpoints}
}

// WithOnFinish attaches an optional post-save hook invoked when FinishSession succeeds.
func (s *SessionService) WithOnFinish(fn func(context.Context, ctxdomain.Session)) *SessionService {
	s.onFinish = fn
	return s
}

// StartSession starts a new session. If an active session already exists for
// the workspace it is returned unchanged (idempotent).
func (s *SessionService) StartSession(ctx context.Context, workspaceID, purpose, agentName string,
	sessionType ctxdomain.SessionType, whereBinding string) (ctxdomain.Session, error) {

	active, err := s.sessions.FindActive(ctx, workspaceID)
	if err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: find active: %w", err)
	}
	if active != nil {
		return *active, nil
	}

	sess, err := ctxdomain.NewSession(workspaceID, purpose, agentName, sessionType, whereBinding)
	if err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: new session: %w", err)
	}
	if err := s.sessions.Save(ctx, sess); err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: save: %w", err)
	}
	return sess, nil
}

// FinishSession transitions the session to completed.
func (s *SessionService) FinishSession(ctx context.Context, sessionID, summary string) (ctxdomain.Session, error) {
	sess, err := s.sessions.FindByID(ctx, sessionID)
	if err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: find id=%q: %w", sessionID, err)
	}
	if err := sess.Finish(summary); err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: finish: %w", err)
	}
	if err := s.sessions.Save(ctx, sess); err != nil {
		return ctxdomain.Session{}, fmt.Errorf("session_service: save finished: %w", err)
	}
	if s.onFinish != nil {
		s.onFinish(ctx, sess)
	}
	return sess, nil
}

// ListSessions returns all sessions for a workspace ordered by startedAt DESC.
func (s *SessionService) ListSessions(ctx context.Context, workspaceID string) ([]ctxdomain.Session, error) {
	return s.sessions.List(ctx, workspaceID)
}

// ListCheckpoints returns all checkpoints for a session ordered by sequence.
func (s *SessionService) ListCheckpoints(ctx context.Context, sessionID string) ([]ctxdomain.Checkpoint, error) {
	return s.checkpoints.ListBySession(ctx, sessionID)
}

// SaveCheckpoint persists a checkpoint for the session, auto-incrementing sequence.
func (s *SessionService) SaveCheckpoint(ctx context.Context, sessionID, content, currentAction, planState string) (ctxdomain.Checkpoint, error) {
	// A checkpoint's session_id is an FK to ctx_sessions; a missing session
	// would surface as a raw insert failure (500). Validate up-front so the
	// handler maps it to 404 via ErrSessionNotFound.
	if _, err := s.sessions.FindByID(ctx, sessionID); err != nil {
		return ctxdomain.Checkpoint{}, fmt.Errorf("session_service: save checkpoint: %w", err)
	}
	seq, err := s.checkpoints.NextSequence(ctx, sessionID)
	if err != nil {
		return ctxdomain.Checkpoint{}, fmt.Errorf("session_service: next_seq id=%q: %w", sessionID, err)
	}
	cp, err := ctxdomain.NewCheckpoint(sessionID, seq, content, currentAction, planState)
	if err != nil {
		return ctxdomain.Checkpoint{}, fmt.Errorf("session_service: new checkpoint: %w", err)
	}
	if err := s.checkpoints.Save(ctx, cp); err != nil {
		return ctxdomain.Checkpoint{}, fmt.Errorf("session_service: save checkpoint: %w", err)
	}
	return cp, nil
}

// NoteService orchestrates note and todo use cases.
type NoteService struct {
	notes ctxdomain.NoteRepository
	todos ctxdomain.TodoRepository
}

// NewNoteService constructs a NoteService with required repositories.
func NewNoteService(notes ctxdomain.NoteRepository, todos ctxdomain.TodoRepository) *NoteService {
	return &NoteService{notes: notes, todos: todos}
}

// AddNote persists a new Note and returns it.
func (s *NoteService) AddNote(ctx context.Context, workspaceID, sessionID, content string,
	noteType ctxdomain.NoteType, tags []string) (ctxdomain.Note, error) {
	n, err := ctxdomain.NewNote(workspaceID, sessionID, content, noteType, tags)
	if err != nil {
		return ctxdomain.Note{}, fmt.Errorf("note_service: new note: %w", err)
	}
	if err := s.notes.Save(ctx, n); err != nil {
		return ctxdomain.Note{}, fmt.Errorf("note_service: save: %w", err)
	}
	return n, nil
}

// AddTodo persists a new Todo and returns it.
func (s *NoteService) AddTodo(ctx context.Context, workspaceID, sessionID, content string,
	priority int, tags []string) (ctxdomain.Todo, error) {
	t, err := ctxdomain.NewTodo(workspaceID, sessionID, content, priority, tags)
	if err != nil {
		return ctxdomain.Todo{}, fmt.Errorf("note_service: new todo: %w", err)
	}
	if err := s.todos.Save(ctx, t); err != nil {
		return ctxdomain.Todo{}, fmt.Errorf("note_service: save: %w", err)
	}
	return t, nil
}

// ListTodos returns todos for a workspace, optionally filtered by status.
func (s *NoteService) ListTodos(ctx context.Context, workspaceID string, status *ctxdomain.TodoStatus) ([]ctxdomain.Todo, error) {
	return s.todos.List(ctx, workspaceID, status)
}

// CompleteTodo marks a todo as done by ID.
func (s *NoteService) CompleteTodo(ctx context.Context, id string) error {
	return s.todos.Complete(ctx, id)
}

// SearchContext performs ILIKE search across notes for a workspace.
func (s *NoteService) SearchContext(ctx context.Context, workspaceID, query string, opts ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	return s.notes.Search(ctx, workspaceID, query, opts)
}
