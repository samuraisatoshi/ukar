package broker

import "time"

// SubscriberRole determines what a subscriber is permitted to do.
type SubscriberRole string

const (
	RolePublisher  SubscriberRole = "publisher"
	RoleSubscriber SubscriberRole = "subscriber"
	RoleAdmin      SubscriberRole = "admin"
)

var validRoles = map[SubscriberRole]bool{
	RolePublisher:  true,
	RoleSubscriber: true,
	RoleAdmin:      true,
}

// Subscription represents a named consumer's position and access rights on a Topic.
type Subscription struct {
	id          string
	topicID     string
	role        SubscriberRole
	offset      uint64
	ackDeadline time.Duration
	createdAt   time.Time
}

// NewSubscription constructs a Subscription starting at offset 0.
func NewSubscription(id, topicID string, role SubscriberRole, ackDeadline time.Duration, createdAt time.Time) (*Subscription, error) {
	if id == "" {
		return nil, ErrEmptyID
	}
	if topicID == "" {
		return nil, ErrEmptyID
	}
	if !validRoles[role] {
		return nil, ErrInvalidSubscriberRole
	}
	return &Subscription{
		id:          id,
		topicID:     topicID,
		role:        role,
		offset:      0,
		ackDeadline: ackDeadline,
		createdAt:   createdAt,
	}, nil
}

// RehydrateSubscription reconstructs a Subscription from persisted state.
func RehydrateSubscription(id, topicID string, role SubscriberRole, offset uint64, ackDeadline time.Duration, createdAt time.Time) *Subscription {
	return &Subscription{
		id:          id,
		topicID:     topicID,
		role:        role,
		offset:      offset,
		ackDeadline: ackDeadline,
		createdAt:   createdAt,
	}
}

func (s *Subscription) ID() string                  { return s.id }
func (s *Subscription) TopicID() string             { return s.topicID }
func (s *Subscription) Role() SubscriberRole        { return s.role }
func (s *Subscription) Offset() uint64              { return s.offset }
func (s *Subscription) AckDeadline() time.Duration  { return s.ackDeadline }
func (s *Subscription) CreatedAt() time.Time        { return s.createdAt }

// Advance moves the subscription's offset forward to seq.
// It is idempotent: if seq <= current offset the call is a no-op (no error).
// seq must be > 0.
func (s *Subscription) Advance(seq uint64) error {
	if seq == 0 {
		return ErrInvalidSeq
	}
	if seq > s.offset {
		s.offset = seq
	}
	return nil
}
