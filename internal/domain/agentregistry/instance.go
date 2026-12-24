package agentregistry

import (
	"fmt"
	"regexp"
	"time"
)

// InstanceStatus represents the operational state of a running agent instance.
type InstanceStatus string

const (
	InstanceStatusStarting  InstanceStatus = "starting"
	InstanceStatusHealthy   InstanceStatus = "healthy"
	InstanceStatusDegraded  InstanceStatus = "degraded"
	InstanceStatusStopped   InstanceStatus = "stopped"
)

// InstanceID is a UUID v4 string identifier for a running instance.
type InstanceID string

var instanceIDRE = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

// Validate checks that the InstanceID is a valid UUID v4.
func (id InstanceID) Validate() error {
	if id == "" {
		return fmt.Errorf("agentregistry: instance ID cannot be empty")
	}
	if !instanceIDRE.MatchString(string(id)) {
		return fmt.Errorf("agentregistry: instance ID %q is not a valid UUID v4", id)
	}
	return nil
}

// AgentInstance represents a running process of an AgentProfile.
// It tracks liveness (heartbeat) and current load.
type AgentInstance struct {
	ID              InstanceID
	ProfileID       AgentProfileID
	Endpoint        string
	Status          InstanceStatus
	CurrentLoad     int
	LastHeartbeatAt time.Time
	RegisteredAt    time.Time
}

// RecordHeartbeat updates the instance's liveness state.
// The instance transitions to healthy and records the current load.
func (i *AgentInstance) RecordHeartbeat(load int, clock Clock) error {
	if i.Status == InstanceStatusStopped {
		return ErrInvalidInstanceTransition
	}
	i.CurrentLoad = load
	i.LastHeartbeatAt = clock.Now()
	i.Status = InstanceStatusHealthy
	return nil
}

// IsStale returns true if no heartbeat was received within threshold of now.
func (i *AgentInstance) IsStale(threshold time.Duration, now time.Time) bool {
	return now.Sub(i.LastHeartbeatAt) > threshold
}

// Stop transitions the instance to stopped status.
func (i *AgentInstance) Stop() error {
	if i.Status == InstanceStatusStopped {
		return ErrInvalidInstanceTransition
	}
	i.Status = InstanceStatusStopped
	return nil
}
