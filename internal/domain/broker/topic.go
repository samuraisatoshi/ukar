package broker

import (
	"sync"
	"time"
)

// TopicStatus represents the lifecycle state of a Topic.
type TopicStatus string

const (
	TopicStatusActive   TopicStatus = "active"
	TopicStatusInactive TopicStatus = "inactive"
)

// TopicConfig holds the tuneable parameters of a Topic.
type TopicConfig struct {
	// ReplayWindow is how far back the bus will replay messages on re-subscribe.
	ReplayWindow time.Duration
	// MaxPayloadBytes caps the payload size accepted by this topic (0 = unlimited).
	MaxPayloadBytes int
	// DLQDepthLimit caps the number of dead-lettered messages retained (0 = unlimited).
	DLQDepthLimit int
}

// Topic is the aggregate root for the broker bounded context.
// It governs publishing policy (payload size, replay window, DLQ depth)
// and its own lifecycle (active / inactive).
// Status() is safe for concurrent reads; Deactivate/Activate are not
// intended for hot paths and should be serialised by the caller or app service.
type Topic struct {
	id          string
	workspaceID string
	config      TopicConfig
	mu          sync.RWMutex
	status      TopicStatus
	createdAt   time.Time
}

// NewTopic constructs an active Topic.
func NewTopic(id, workspaceID string, cfg TopicConfig, createdAt time.Time) (*Topic, error) {
	if id == "" {
		return nil, ErrEmptyID
	}
	if workspaceID == "" {
		return nil, ErrInvalidTopicName
	}
	return &Topic{
		id:          id,
		workspaceID: workspaceID,
		config:      cfg,
		status:      TopicStatusActive,
		createdAt:   createdAt,
	}, nil
}

// RehydrateTopic reconstructs a Topic from persisted state (used by the repo layer).
func RehydrateTopic(id, workspaceID string, cfg TopicConfig, status TopicStatus, createdAt time.Time) *Topic {
	return &Topic{
		id:          id,
		workspaceID: workspaceID,
		config:      cfg,
		status:      status,
		createdAt:   createdAt,
	}
}

func (t *Topic) ID() string          { return t.id }
func (t *Topic) WorkspaceID() string { return t.workspaceID }
func (t *Topic) Config() TopicConfig { return t.config }
func (t *Topic) CreatedAt() time.Time { return t.createdAt }

// Status returns the current lifecycle status. Safe for concurrent reads.
func (t *Topic) Status() TopicStatus {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.status
}

// Deactivate moves the topic to inactive. Idempotent: returns ErrTopicAlreadyInactive
// if the topic is already inactive.
func (t *Topic) Deactivate() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status == TopicStatusInactive {
		return ErrTopicAlreadyInactive
	}
	t.status = TopicStatusInactive
	return nil
}

// Activate re-enables a deactivated topic.
func (t *Topic) Activate() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status == TopicStatusActive {
		return nil
	}
	t.status = TopicStatusActive
	return nil
}

// ValidatePayload returns ErrPayloadTooLarge if the payload exceeds the configured
// limit. A limit of 0 means unlimited.
func (t *Topic) ValidatePayload(payload []byte) error {
	t.mu.RLock()
	limit := t.config.MaxPayloadBytes
	t.mu.RUnlock()
	if limit > 0 && len(payload) > limit {
		return ErrPayloadTooLarge
	}
	return nil
}
