package broker

import "time"

// DeadLetter records a Message that could not be delivered after all retry attempts.
type DeadLetter struct {
	id        string
	topicID   string
	message   Message
	reason    string
	attempts  int
	expiresAt time.Time
	createdAt time.Time
}

// NewDeadLetter constructs a DeadLetter entry for a failed Message.
func NewDeadLetter(id, topicID string, msg Message, reason string, attempts int, ttl time.Duration, clock Clock) (*DeadLetter, error) {
	if id == "" {
		return nil, ErrEmptyID
	}
	if topicID == "" {
		return nil, ErrEmptyID
	}
	if reason == "" {
		return nil, ErrEmptyReason
	}
	now := clock.Now()
	return &DeadLetter{
		id:        id,
		topicID:   topicID,
		message:   msg,
		reason:    reason,
		attempts:  attempts,
		expiresAt: now.Add(ttl),
		createdAt: now,
	}, nil
}

// RehydrateDeadLetter reconstructs a DeadLetter from persisted state.
func RehydrateDeadLetter(id, topicID string, msg Message, reason string, attempts int, expiresAt, createdAt time.Time) *DeadLetter {
	return &DeadLetter{
		id:        id,
		topicID:   topicID,
		message:   msg,
		reason:    reason,
		attempts:  attempts,
		expiresAt: expiresAt,
		createdAt: createdAt,
	}
}

func (d *DeadLetter) ID() string         { return d.id }
func (d *DeadLetter) TopicID() string    { return d.topicID }
func (d *DeadLetter) Message() Message   { return d.message }
func (d *DeadLetter) Reason() string     { return d.reason }
func (d *DeadLetter) Attempts() int      { return d.attempts }
func (d *DeadLetter) ExpiresAt() time.Time { return d.expiresAt }
func (d *DeadLetter) CreatedAt() time.Time { return d.createdAt }

// IsExpired returns true if now is after the expiry time.
func (d *DeadLetter) IsExpired(now time.Time) bool {
	return now.After(d.expiresAt)
}
