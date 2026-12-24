package handoff

import "time"

// HandoffDocument captures session state for hand-off between agents or sessions.
type HandoffDocument struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	Content     string    `json:"content"`
	Summary     string    `json:"summary,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// GenerateResult is returned by Generate.
type GenerateResult struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	CreatedAt time.Time `json:"created_at"`
	Message   string    `json:"message"`
}

// ResumeResult is returned by Resume.
type ResumeResult struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// LatestSummaryResult is returned by LatestSummary.
type LatestSummaryResult struct {
	HandoffID string    `json:"handoff_id"`
	SessionID string    `json:"session_id"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}
