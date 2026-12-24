package kanbanintel

// AutoGroomResult is the output of an auto-groom operation.
type AutoGroomResult struct {
	ScopeDoc    string   `json:"scope_doc"`
	SuggestedAC []string `json:"suggested_ac"`
}

// FastTrackResult is the output of a fast-track create+groom operation.
type FastTrackResult struct {
	ScopeDoc string   `json:"scope_doc"`
	AC       []string `json:"ac"`
}

// GcCandidate is a card eligible for garbage collection.
type GcCandidate struct {
	CardID string `json:"card_id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// GcResult is the output of a board-gc operation.
type GcResult struct {
	ToDiscard []GcCandidate `json:"to_discard"`
	Kept      []string      `json:"kept"`
	DryRun    bool          `json:"dry_run"`
}

// ConflictResult is the output of a sprint conflict detection operation.
type ConflictResult struct {
	ConflictLevel string   `json:"conflict_level"` // "none" | "minor" | "major"
	Reason        string   `json:"reason"`
	Options       []string `json:"options"`
}
