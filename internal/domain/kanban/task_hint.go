package kanban

// SuggestedTasksMetaKey is the card metadata key where task decomposition
// hints are stored after grooming-validate runs.
const SuggestedTasksMetaKey = "suggested_tasks"

// TaskHint is a lightweight suggestion for a cardtask unit produced during
// grooming. It is returned in the grooming-validate response and may be used
// as seed input for cardtask-decompose. No task is created automatically.
type TaskHint struct {
	// Name is the DDD module/class name (snake_case), e.g. "ac_completeness_evaluator".
	Name string `json:"name"`
	// Type is the DDD boundary kind: aggregate, class, or interface.
	Type string `json:"type"`
	// Rationale is a one-sentence justification derived from the AC or dimension.
	Rationale string `json:"rationale"`
}
