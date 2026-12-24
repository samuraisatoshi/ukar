// Package sessionqa defines the domain model for cross-agent Q&A channels.
package sessionqa

import "time"

// QAItem represents a single Q&A entry in a named channel.
type QAItem struct {
	ID          int64     `json:"id"`
	Channel     string    `json:"channel"`
	EntryID     string    `json:"entry_id"` // e.g. "Q001-auth-token-expiry"
	Question    string    `json:"question"`
	Answer      string    `json:"answer,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Status      string    `json:"status"` // open | answered | decided
	TargetAgent string    `json:"target_agent,omitempty"`
	AskedBy     string    `json:"asked_by,omitempty"`
	AnsweredBy  string    `json:"answered_by,omitempty"`
	DecidedBy   string    `json:"decided_by,omitempty"`
	FileRefs    []string  `json:"file_refs"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
