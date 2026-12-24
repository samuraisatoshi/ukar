package context

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// NoteType categorises the semantic kind of a note.
type NoteType string

const (
	NoteTypeNote      NoteType = "note"
	NoteTypeDecision  NoteType = "decision"
	NoteTypeDiscovery NoteType = "discovery"
	NoteTypeBlocker   NoteType = "blocker"
)

// Note is a persisted context observation tied to a workspace.
type Note struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	SessionID   string    `json:"session_id,omitempty"`
	Content     string    `json:"content"`
	Type        NoteType  `json:"type"`
	Tags        []string  `json:"tags"`
	CreatedAt   time.Time `json:"created_at"`
}

// NewNote constructs a Note with a fresh UUID.
func NewNote(workspaceID, sessionID, content string, noteType NoteType, tags []string) (Note, error) {
	if workspaceID == "" {
		return Note{}, errors.New("context: note workspaceID cannot be empty")
	}
	if content == "" {
		return Note{}, errors.New("context: note content cannot be empty")
	}
	if noteType == "" {
		noteType = NoteTypeNote
	}
	if tags == nil {
		tags = []string{}
	}
	return Note{
		ID:          uuid.NewString(),
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
		Content:     content,
		Type:        noteType,
		Tags:        tags,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

// TodoStatus tracks the completion state of a Todo.
type TodoStatus string

const (
	TodoStatusOpen TodoStatus = "open"
	TodoStatusDone TodoStatus = "done"
)

// Todo is a trackable action item tied to a workspace session.
type Todo struct {
	ID          string
	WorkspaceID string
	SessionID   string
	Content     string
	Status      TodoStatus
	Priority    int
	Tags        []string
	CreatedAt   time.Time
}

// NewTodo constructs a Todo with a fresh UUID.
func NewTodo(workspaceID, sessionID, content string, priority int, tags []string) (Todo, error) {
	if workspaceID == "" {
		return Todo{}, errors.New("context: todo workspaceID cannot be empty")
	}
	if content == "" {
		return Todo{}, errors.New("context: todo content cannot be empty")
	}
	if priority < 1 || priority > 5 {
		return Todo{}, errors.New("context: todo priority must be 1-5")
	}
	if tags == nil {
		tags = []string{}
	}
	return Todo{
		ID:          uuid.NewString(),
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
		Content:     content,
		Status:      TodoStatusOpen,
		Priority:    priority,
		Tags:        tags,
		CreatedAt:   time.Now().UTC(),
	}, nil
}
