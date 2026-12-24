package workspacehealth

import "time"

// DegradationEvent is an immutable value object recording a health-status
// transition for a workspace. The table is append-only (no UPDATE/DELETE).
type DegradationEvent struct {
	ID          string
	WorkspaceID string
	FromStatus  HealthStatus
	ToStatus    HealthStatus
	OccurredAt  time.Time
}

// DetectTransition returns a DegradationEvent when prev and curr differ,
// or nil when the status is unchanged. The caller is responsible for
// generating ID and persisting via DegradationWriter.
func DetectTransition(workspaceID string, prev, curr HealthStatus, at time.Time) *DegradationEvent {
	if prev == curr {
		return nil
	}
	return &DegradationEvent{
		WorkspaceID: workspaceID,
		FromStatus:  prev,
		ToStatus:    curr,
		OccurredAt:  at,
	}
}
