package kb

import "context"

// KBRef is a lightweight reference to a KB entry.
type KBRef struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Confidence float32 `json:"confidence"`
	Status     string  `json:"status"`
}

// ConfidenceTiers breaks down KB entries by confidence band.
type ConfidenceTiers struct {
	High   int `json:"high"`   // confidence >= 0.85
	Medium int `json:"medium"` // 0.65 <= confidence < 0.85
	Low    int `json:"low"`    // confidence < 0.65
}

// SprintKBSummary aggregates KB learning captured during a sprint.
type SprintKBSummary struct {
	Count                 int             `json:"count"`
	Entries               []KBRef         `json:"entries"`
	EscalationCandidates  []KBRef         `json:"escalation_candidates,omitempty"`
	FailedAttemptInsights []string        `json:"failed_attempt_insights,omitempty"`
	ConfidenceTiers       ConfidenceTiers `json:"confidence_tiers"`
}

// KBSprintAggregator is the domain port for sprint KB summarisation.
type KBSprintAggregator interface {
	Summarize(ctx context.Context, sprintID, workspaceID string) (*SprintKBSummary, error)
}
