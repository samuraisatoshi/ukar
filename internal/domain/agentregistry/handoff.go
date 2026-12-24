package agentregistry

import (
	"fmt"
	"regexp"
	"time"
)

// HandoffStatus represents the lifecycle state of a handoff request.
type HandoffStatus string

const (
	HandoffStatusPending      HandoffStatus = "pending"
	HandoffStatusAcknowledged HandoffStatus = "acknowledged"
	HandoffStatusCompleted    HandoffStatus = "completed"
	HandoffStatusTimeout      HandoffStatus = "timeout"
)

// HandoffID is a UUID v4 string identifier for a handoff request.
type HandoffID string

var handoffIDRE = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

// Validate checks that the HandoffID is a valid UUID v4.
func (id HandoffID) Validate() error {
	if id == "" {
		return fmt.Errorf("agentregistry: handoff ID cannot be empty")
	}
	if !handoffIDRE.MatchString(string(id)) {
		return fmt.Errorf("agentregistry: handoff ID %q is not a valid UUID v4", id)
	}
	return nil
}

// HandoffRequest represents a work-item delegation from one agent to another.
// Transitions: pending → acknowledged → completed
//                      ↘ timeout (from pending or acknowledged)
//                        ↓ retry (from timeout → pending)
type HandoffRequest struct {
	ID               HandoffID
	WorkItemID       string
	SourceAgentID    AgentProfileID
	TargetInstanceID InstanceID
	Instructions     string
	ContextSnapshot  map[string]string
	RetryCount       int
	Status           HandoffStatus
	SentAt           time.Time
	AckDeadline      time.Time
	AckedAt          time.Time
	CompletedAt      time.Time
}

// Acknowledge transitions from pending → acknowledged and records the ack time.
func (h *HandoffRequest) Acknowledge(clock Clock) error {
	if h.Status != HandoffStatusPending {
		return fmt.Errorf("%w: cannot acknowledge from %q", ErrInvalidHandoffTransition, h.Status)
	}
	h.Status = HandoffStatusAcknowledged
	h.AckedAt = clock.Now()
	return nil
}

// Complete transitions from acknowledged → completed and records completion time.
func (h *HandoffRequest) Complete(clock Clock) error {
	if h.Status != HandoffStatusAcknowledged {
		return fmt.Errorf("%w: cannot complete from %q", ErrInvalidHandoffTransition, h.Status)
	}
	h.Status = HandoffStatusCompleted
	h.CompletedAt = clock.Now()
	return nil
}

// MarkTimeout transitions from pending or acknowledged → timeout.
func (h *HandoffRequest) MarkTimeout() error {
	if h.Status != HandoffStatusPending && h.Status != HandoffStatusAcknowledged {
		return fmt.Errorf("%w: cannot timeout from %q", ErrInvalidHandoffTransition, h.Status)
	}
	h.Status = HandoffStatusTimeout
	return nil
}

// Retry transitions from timeout → pending, increments RetryCount, and resets AckDeadline.
func (h *HandoffRequest) Retry(ackTimeout time.Duration, clock Clock) error {
	if h.Status != HandoffStatusTimeout {
		return fmt.Errorf("%w: cannot retry from %q", ErrInvalidHandoffTransition, h.Status)
	}
	h.RetryCount++
	h.Status = HandoffStatusPending
	h.AckDeadline = clock.Now().Add(ackTimeout)
	return nil
}

// IsTimedOut returns true if the AckDeadline has passed and the request is still pending or acknowledged.
func (h *HandoffRequest) IsTimedOut(now time.Time) bool {
	return (h.Status == HandoffStatusPending || h.Status == HandoffStatusAcknowledged) &&
		now.After(h.AckDeadline)
}
