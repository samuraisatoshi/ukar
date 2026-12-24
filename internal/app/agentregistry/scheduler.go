package agentregistry

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var (
	ErrCircuitOpen = errors.New("agentscheduler: circuit open — instance unavailable")
)

// AgentStatusView is a read model combining instance state and process liveness.
type AgentStatusView struct {
	Instance agentregistry.AgentInstance
	IsAlive  bool
}

// AgentSchedulerService orchestrates agent lifecycle: spawn, message, handoff, status.
type AgentSchedulerService struct {
	instances  agentregistry.AgentInstanceRepo
	handoffs   agentregistry.HandoffRepo
	session    AgentSessionPort
	supervisor AgentProcessSupervisor
	delivery   AgentDeliveryPort
	clock      agentregistry.Clock

	mu       sync.Mutex
	failures map[agentregistry.InstanceID]int // consecutive send failures
}


// NewAgentSchedulerService constructs AgentSchedulerService.
func NewAgentSchedulerService(
	instances agentregistry.AgentInstanceRepo,
	handoffs agentregistry.HandoffRepo,
	session AgentSessionPort,
	supervisor AgentProcessSupervisor,
	delivery AgentDeliveryPort,
	clock agentregistry.Clock,
) *AgentSchedulerService {
	return &AgentSchedulerService{
		instances:  instances,
		handoffs:   handoffs,
		session:    session,
		supervisor: supervisor,
		delivery:   delivery,
		clock:      clock,
		failures:   make(map[agentregistry.InstanceID]int),
	}
}


// SpawnForCapability returns an existing healthy instance for capability, or
// creates a new one. Idempotent: repeated calls return the same instance_id
// when one is already healthy.
func (s *AgentSchedulerService) SpawnForCapability(ctx context.Context, capability string) (agentregistry.AgentInstance, error) {
	inst, err := s.instances.FindLeastLoaded(ctx, capability)
	if err == nil {
		return inst, nil
	}
	if !errors.Is(err, agentregistry.ErrInstanceNotFound) {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: find instance: %w", err)
	}

	// No healthy instance — create one via the session port.
	endpoint := fmt.Sprintf("http://localhost:%d", 9000) // placeholder; real impl uses dynamic allocation
	instanceID, err := s.session.CreateSession(ctx, agentregistry.AgentProfileID(capability), endpoint)
	if err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: create session: %w", err)
	}

	now := s.clock.Now()
	inst = agentregistry.AgentInstance{
		ID:              instanceID,
		ProfileID:       agentregistry.AgentProfileID(capability),
		Endpoint:        endpoint,
		Status:          agentregistry.InstanceStatusStarting,
		LastHeartbeatAt: now,
		RegisteredAt:    now,
	}
	if err := s.instances.Save(ctx, inst); err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: save instance: %w", err)
	}
	return inst, nil
}

// SendMessage delivers a payload to an instance with 3-attempt exponential
// backoff. Returns ErrCircuitOpen after 3 consecutive failures.
func (s *AgentSchedulerService) SendMessage(ctx context.Context, instanceID agentregistry.InstanceID, payload string) error {
	s.mu.Lock()
	if s.failures[instanceID] >= 3 {
		s.mu.Unlock()
		return ErrCircuitOpen
	}
	s.mu.Unlock()

	inst, err := s.instances.FindByID(ctx, instanceID)
	if err != nil {
		return fmt.Errorf("scheduler: find instance: %w", err)
	}
	if inst.Status == agentregistry.InstanceStatusStopped {
		s.mu.Lock()
		s.failures[instanceID]++
		s.mu.Unlock()
		return ErrCircuitOpen
	}

	backoff := 100 * time.Millisecond
	for attempt := 0; attempt < 3; attempt++ {
		s.mu.Lock()
		if s.failures[instanceID] >= 3 {
			s.mu.Unlock()
			return ErrCircuitOpen
		}
		s.mu.Unlock()

		sendErr := s.doSend(ctx, inst, payload)
		if sendErr == nil {
			s.mu.Lock()
			s.failures[instanceID] = 0
			s.mu.Unlock()
			return nil
		}

		s.mu.Lock()
		s.failures[instanceID]++
		s.mu.Unlock()

		if attempt < 2 {
			time.Sleep(backoff)
			backoff *= 2
		}
	}

	s.mu.Lock()
	if s.failures[instanceID] >= 3 {
		s.mu.Unlock()
		return ErrCircuitOpen
	}
	s.mu.Unlock()
	return fmt.Errorf("scheduler: send failed after 3 attempts")
}

// doSend delivers payload to the agent instance via the AgentDeliveryPort.
func (s *AgentSchedulerService) doSend(ctx context.Context, inst agentregistry.AgentInstance, payload string) error {
	if inst.Status == agentregistry.InstanceStatusStopped || inst.Status == agentregistry.InstanceStatusDegraded {
		return fmt.Errorf("instance %s is not healthy", inst.ID)
	}
	return s.delivery.Deliver(ctx, inst.ID, payload, nil)
}


// CreateHandoff creates a HandoffRequest idempotently.
// If a pending handoff for (work_item_id, target_instance_id) already exists, it is returned.
func (s *AgentSchedulerService) CreateHandoff(ctx context.Context, req agentregistry.HandoffRequest) (agentregistry.HandoffRequest, error) {
	existing, err := s.handoffs.FindByWorkItem(ctx, req.WorkItemID)
	if err == nil {
		for _, h := range existing {
			if h.TargetInstanceID == req.TargetInstanceID &&
				(h.Status == agentregistry.HandoffStatusPending || h.Status == agentregistry.HandoffStatusAcknowledged) {
				return h, nil
			}
		}
	}

	req.Status = agentregistry.HandoffStatusPending
	req.SentAt = s.clock.Now()
	if err := s.handoffs.Save(ctx, req); err != nil {
		return agentregistry.HandoffRequest{}, fmt.Errorf("scheduler: save handoff: %w", err)
	}
	return req, nil
}

// RecordHeartbeat updates the heartbeat for a running instance.
func (s *AgentSchedulerService) RecordHeartbeat(ctx context.Context, id agentregistry.InstanceID, load int) (agentregistry.AgentInstance, error) {
	inst, err := s.instances.FindByID(ctx, id)
	if err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: heartbeat find: %w", err)
	}
	if err := inst.RecordHeartbeat(load, s.clock); err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: heartbeat record: %w", err)
	}
	if err := s.instances.Save(ctx, inst); err != nil {
		return agentregistry.AgentInstance{}, fmt.Errorf("scheduler: heartbeat save: %w", err)
	}
	return inst, nil
}

// GetHandoffsByWorkItem returns all handoff requests for a work item ID.
func (s *AgentSchedulerService) GetHandoffsByWorkItem(ctx context.Context, workItemID string) ([]agentregistry.HandoffRequest, error) {
	return s.handoffs.FindByWorkItem(ctx, workItemID)
}

// GetStatus returns a combined view of instance state and process liveness.
func (s *AgentSchedulerService) GetStatus(ctx context.Context, instanceID agentregistry.InstanceID) (AgentStatusView, error) {
	inst, err := s.instances.FindByID(ctx, instanceID)
	if err != nil {
		return AgentStatusView{}, fmt.Errorf("scheduler: find instance: %w", err)
	}
	alive, err := s.supervisor.IsAlive(ctx, instanceID)
	if err != nil {
		return AgentStatusView{}, fmt.Errorf("scheduler: is alive: %w", err)
	}
	return AgentStatusView{Instance: inst, IsAlive: alive}, nil
}
