// Package agentcontext holds the EpicAgentProfile/CardAgentProfile aggregates
// (EP-AGENT-PROFILE-HIERARCHY): durable working-context (skills/learnings/
// dos/donts) scoped to a kanban Epic or Card. Distinct from agentregistry —
// that package is global agent IDENTITY (a named teammate's system prompt
// across all work); this package is per-EPIC/per-CARD WORKING CONTEXT,
// merged and injected regardless of which named agent executes the work.
package agentcontext

import "time"

// EpicAgentProfile is the broad, stable working context for every card in an
// epic: skills to bring, learnings accumulated, and dos/donts to respect.
type EpicAgentProfile struct {
	EpicID    string
	Skills    []string
	Learnings []string
	Dos       []string
	Donts     []string
	UpdatedAt time.Time
}

// CardAgentProfile extends the epic's profile for one specific card. It never
// stores the parent EpicID — ResolveService looks up the card's current
// EpicID live via kanban.CardReader on every Resolve call, so a card
// reassigned to a different epic (kanban.card-assign-epic) is never left
// pointing at a stale epic profile.
type CardAgentProfile struct {
	CardID    string
	Skills    []string
	Learnings []string
	Dos       []string
	Donts     []string
	UpdatedAt time.Time
}

// ArtifactRecord traces one file produced/touched while working a card,
// scoped to the card's epic at the time it was recorded (CD-CARD-ARTIFACT-LEDGER).
// Enables maintenance-time context recovery without rereading the whole epic,
// and feeds the epic-level adversarial gate with the exact file set to audit.
type ArtifactRecord struct {
	CardID     string
	EpicID     string // resolved live at record time; empty if the card has no epic
	FilePath   string
	RecordedAt time.Time
}

// ResolvedProfile is the merged working context for a card: each field is the
// epic's items followed by the card's items (union, not deduplicated across
// levels — a card-level Dont may specialize an epic-level one without being
// filtered out; the more specific, later item carries practical precedence
// for whoever reads the merged view).
type ResolvedProfile struct {
	CardID    string
	EpicID    string // empty when the card has no epic
	Skills    []string
	Learnings []string
	Dos       []string
	Donts     []string
}
