package kb

import "context"

// ActivateRequest carries the payload for a Hebbian activation event.
type ActivateRequest struct {
	SessionID  string
	CardID     string
	KBEntryIDs []string
	Outcome    string // success|overridden|inconclusive
}

// ActivateResult summarises the outcomes of a Hebbian activation transaction.
type ActivateResult struct {
	Activated         int                `json:"activated"`
	LinksUpdated      int                `json:"links_updated"`
	ConfidenceChanges []ConfidenceChange `json:"confidence_changes,omitempty"`
}

// ConfidenceChange records how confidence shifted for one entry.
type ConfidenceChange struct {
	ID  string  `json:"id"`
	Old float32 `json:"old"`
	New float32 `json:"new"`
}

// KBActivator is the domain port for Hebbian activation updates.
type KBActivator interface {
	Activate(ctx context.Context, req ActivateRequest) (ActivateResult, error)
}
