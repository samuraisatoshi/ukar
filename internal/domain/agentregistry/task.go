package agentregistry

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Task-specific domain errors.
var (
	ErrInvalidTaskTransition = errors.New("agentregistry: invalid task status transition")
	ErrInvalidRole           = errors.New("agentregistry: invalid history entry role")
	ErrInvalidArtifactType   = errors.New("agentregistry: invalid artifact type")
	ErrTaskNotFound          = errors.New("agentregistry: task not found")
)

// TaskID is a UUID v4 string identifier for an AgentTask.
type TaskID string

var taskIDRE = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

// Validate checks that the TaskID is a valid UUID v4.
func (id TaskID) Validate() error {
	if id == "" {
		return fmt.Errorf("agentregistry: task ID cannot be empty")
	}
	if !taskIDRE.MatchString(string(id)) {
		return fmt.Errorf("agentregistry: task ID %q is not a valid UUID v4", id)
	}
	return nil
}

// TaskStatus represents the lifecycle state of an AgentTask.
type TaskStatus string

const (
	TaskSubmitted TaskStatus = "submitted"
	TaskWorking   TaskStatus = "working"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskCancelled TaskStatus = "cancelled"
)

// TaskHistoryEntry records a single message event in the task conversation.
type TaskHistoryEntry struct {
	Role       string    // "user" | "agent" | "tool"
	Content    string
	OccurredAt time.Time
}

var validHistoryRoles = map[string]struct{}{
	"user": {}, "agent": {}, "tool": {},
}

// TaskArtifact represents a deliverable produced by an AgentTask.
type TaskArtifact struct {
	Type string // "code" | "document" | "data"
	Name string
	URI  string
}

var validArtifactTypes = map[string]struct{}{
	"code": {}, "document": {}, "data": {},
}

// AgentTask is the aggregate root that tracks execution of a single agent work item.
// Transitions: submitted -> working -> completed
//                                   -> failed
//              submitted|working    -> cancelled
type AgentTask struct {
	ID         TaskID
	AgentID    AgentProfileID
	InstanceID InstanceID
	Status     TaskStatus
	History    []TaskHistoryEntry
	Artifacts  []TaskArtifact
	ErrorMsg   string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// NewAgentTask creates a new AgentTask in submitted state with the initial user prompt.
// agentID must be non-empty; initialPrompt must be non-empty.
func NewAgentTask(agentID AgentProfileID, initialPrompt string, clock Clock) (AgentTask, error) {
	if agentID == "" {
		return AgentTask{}, fmt.Errorf("agentregistry: agentID cannot be empty")
	}
	if initialPrompt == "" {
		return AgentTask{}, fmt.Errorf("agentregistry: initialPrompt cannot be empty")
	}
	now := clock.Now()
	return AgentTask{
		AgentID:   agentID,
		Status:    TaskSubmitted,
		History:   []TaskHistoryEntry{{Role: "user", Content: initialPrompt, OccurredAt: now}},
		Artifacts: []TaskArtifact{},
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// Start transitions the task from submitted -> working.
func (t *AgentTask) Start(clock Clock) error {
	if t.Status != TaskSubmitted {
		return fmt.Errorf("%w: cannot start from %q", ErrInvalidTaskTransition, t.Status)
	}
	t.Status = TaskWorking
	t.UpdatedAt = clock.Now()
	return nil
}

// Complete transitions the task from working -> completed.
func (t *AgentTask) Complete(clock Clock) error {
	if t.Status != TaskWorking {
		return fmt.Errorf("%w: cannot complete from %q", ErrInvalidTaskTransition, t.Status)
	}
	t.Status = TaskCompleted
	t.UpdatedAt = clock.Now()
	return nil
}

// Fail transitions the task from working -> failed and records the failure reason.
func (t *AgentTask) Fail(reason string, clock Clock) error {
	if t.Status != TaskWorking {
		return fmt.Errorf("%w: cannot fail from %q", ErrInvalidTaskTransition, t.Status)
	}
	t.Status = TaskFailed
	t.ErrorMsg = reason
	t.UpdatedAt = clock.Now()
	return nil
}

// Cancel transitions the task from submitted or working -> cancelled.
func (t *AgentTask) Cancel(clock Clock) error {
	if t.Status != TaskSubmitted && t.Status != TaskWorking {
		return fmt.Errorf("%w: cannot cancel from %q", ErrInvalidTaskTransition, t.Status)
	}
	t.Status = TaskCancelled
	t.UpdatedAt = clock.Now()
	return nil
}

// AppendHistory adds a new entry to the task conversation history.
// role must be one of: "user", "agent", "tool".
func (t *AgentTask) AppendHistory(role, content string, clock Clock) error {
	if _, ok := validHistoryRoles[role]; !ok {
		return fmt.Errorf("%w: %q", ErrInvalidRole, role)
	}
	now := clock.Now()
	t.History = append(t.History, TaskHistoryEntry{
		Role:       role,
		Content:    content,
		OccurredAt: now,
	})
	t.UpdatedAt = now
	return nil
}

// AddArtifact attaches a deliverable to the task.
// artifact.Type must be one of: "code", "document", "data". Name must be non-empty.
func (t *AgentTask) AddArtifact(artifact TaskArtifact) error {
	if _, ok := validArtifactTypes[artifact.Type]; !ok {
		return fmt.Errorf("%w: %q", ErrInvalidArtifactType, artifact.Type)
	}
	if artifact.Name == "" {
		return fmt.Errorf("agentregistry: artifact name cannot be empty")
	}
	t.Artifacts = append(t.Artifacts, artifact)
	return nil
}
