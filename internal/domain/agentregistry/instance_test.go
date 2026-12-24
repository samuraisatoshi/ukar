package agentregistry_test

import (
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var (
	fixedNow    = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	validUUIDv4 = domain.InstanceID("550e8400-e29b-41d4-a716-446655440000")
)

// domainClock is a fixed-time Clock for domain tests.
type domainClock struct{ t time.Time }

func (c domainClock) Now() time.Time { return c.t }

func newInstance() domain.AgentInstance {
	return domain.AgentInstance{
		ID:              validUUIDv4,
		ProfileID:       "test-profile",
		Endpoint:        "http://localhost:9001",
		Status:          domain.InstanceStatusStarting,
		LastHeartbeatAt: fixedNow.Add(-3 * time.Minute),
		RegisteredAt:    fixedNow.Add(-5 * time.Minute),
	}
}

func TestInstanceID_Validate(t *testing.T) {
	cases := []struct {
		id    domain.InstanceID
		valid bool
	}{
		{"550e8400-e29b-41d4-a716-446655440000", true},
		{"", false},
		{"not-a-uuid", false},
		{"550e8400-e29b-31d4-a716-446655440000", false}, // v3, not v4
	}
	for _, tc := range cases {
		err := tc.id.Validate()
		if tc.valid && err != nil {
			t.Errorf("Validate(%q): unexpected error: %v", tc.id, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("Validate(%q): expected error, got nil", tc.id)
		}
	}
}

func TestAgentInstance_IsStale(t *testing.T) {
	inst := newInstance()
	// LastHeartbeatAt = fixedNow - 3min; threshold = 2min; now = fixedNow → stale
	if !inst.IsStale(2*time.Minute, fixedNow) {
		t.Error("IsStale(2min): expected true for 3min-old heartbeat")
	}
	// threshold = 5min → not stale
	if inst.IsStale(5*time.Minute, fixedNow) {
		t.Error("IsStale(5min): expected false for 3min-old heartbeat")
	}
}

func TestAgentInstance_RecordHeartbeat(t *testing.T) {
	inst := newInstance()
	clk := domainClock{t: fixedNow}

	if err := inst.RecordHeartbeat(42, clk); err != nil {
		t.Fatalf("RecordHeartbeat: %v", err)
	}
	if inst.Status != domain.InstanceStatusHealthy {
		t.Errorf("want status healthy, got %q", inst.Status)
	}
	if inst.CurrentLoad != 42 {
		t.Errorf("want load 42, got %d", inst.CurrentLoad)
	}
	if !inst.LastHeartbeatAt.Equal(fixedNow) {
		t.Errorf("want LastHeartbeatAt %v, got %v", fixedNow, inst.LastHeartbeatAt)
	}
	// After heartbeat: no longer stale within threshold
	if inst.IsStale(2*time.Minute, fixedNow) {
		t.Error("IsStale after RecordHeartbeat: expected false")
	}
}

func TestAgentInstance_RecordHeartbeat_StoppedRejects(t *testing.T) {
	inst := newInstance()
	inst.Status = domain.InstanceStatusStopped
	err := inst.RecordHeartbeat(1, domainClock{t: fixedNow})
	if !errors.Is(err, domain.ErrInvalidInstanceTransition) {
		t.Errorf("want ErrInvalidInstanceTransition, got %v", err)
	}
}

func TestAgentInstance_Stop(t *testing.T) {
	inst := newInstance()
	if err := inst.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if inst.Status != domain.InstanceStatusStopped {
		t.Errorf("want stopped, got %q", inst.Status)
	}
	// Double-stop should error
	if err := inst.Stop(); !errors.Is(err, domain.ErrInvalidInstanceTransition) {
		t.Errorf("double-stop: want ErrInvalidInstanceTransition, got %v", err)
	}
}
