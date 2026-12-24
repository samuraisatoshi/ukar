package context

import (
	"errors"
	"fmt"
	"time"
)

// Checkpoint is an immutable snapshot of session state at a point in time.
type Checkpoint struct {
	ID            string    `json:"id"`
	SessionID     string    `json:"session_id"`
	Sequence      int       `json:"sequence"`
	Content       string    `json:"content"`
	CurrentAction string    `json:"current_action,omitempty"`
	PlanState     string    `json:"plan_state,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// NewCheckpoint constructs a Checkpoint and assigns its canonical ID.
func NewCheckpoint(sessionID string, sequence int, content, currentAction, planState string) (Checkpoint, error) {
	if sessionID == "" {
		return Checkpoint{}, errors.New("context: checkpoint sessionID cannot be empty")
	}
	if sequence <= 0 {
		return Checkpoint{}, errors.New("context: checkpoint sequence must be positive")
	}
	if content == "" {
		return Checkpoint{}, errors.New("context: checkpoint content cannot be empty")
	}
	return Checkpoint{
		ID:            fmt.Sprintf("%s--cp-%d", sessionID, sequence),
		SessionID:     sessionID,
		Sequence:      sequence,
		Content:       content,
		CurrentAction: currentAction,
		PlanState:     planState,
		CreatedAt:     time.Now().UTC(),
	}, nil
}
