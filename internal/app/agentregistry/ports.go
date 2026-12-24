package agentregistry

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// AgentSessionPort creates a new running session for an agent profile.
// Implementations may call an external process manager, container runtime, etc.
type AgentSessionPort interface {
	CreateSession(ctx context.Context, profileID agentregistry.AgentProfileID, endpoint string) (agentregistry.InstanceID, error)
}

// ManagedInstance is a read-model row describing one process a supervisor
// launched, for observability across sessions (CD-A2A-PROCESS-SUPERVISOR) —
// any session can list what is running/stale without having spawned it
// itself, since the supervisor lives in the single shared ukar-core process.
type ManagedInstance struct {
	InstanceID agentregistry.InstanceID
	Name       string
	CWD        string
	State      string
	Status     string
	StartedAt  time.Time
}

// AgentProcessSupervisor manages the lifecycle of running agent processes.
type AgentProcessSupervisor interface {
	// Spawn launches a new agent process for profile and returns the
	// InstanceID it registered itself under. This is an OUTPUT, not an input:
	// implementations that launch via `claude --background` cannot honor a
	// caller-supplied ID (the CLI assigns its own session ID and ignores
	// --session-id — confirmed empirically, CD-A2A-PROCESS-SUPERVISOR).
	Spawn(ctx context.Context, profile agentregistry.AgentProfile) (agentregistry.InstanceID, error)
	Terminate(ctx context.Context, id agentregistry.InstanceID) error
	IsAlive(ctx context.Context, id agentregistry.InstanceID) (bool, error)
	// ListManaged returns every instance this supervisor knows about, for
	// cross-session observability (list active/stale, decide what to kill).
	ListManaged(ctx context.Context) ([]ManagedInstance, error)
}

// NopAgentSessionPort is a no-op session port that generates a deterministic
// InstanceID from the profileID. Used until a real session manager is wired.
type NopAgentSessionPort struct{}

func (NopAgentSessionPort) CreateSession(_ context.Context, profileID agentregistry.AgentProfileID, _ string) (agentregistry.InstanceID, error) {
	// Deterministic UUID-shaped ID derived from profile — idempotent across calls.
	return agentregistry.InstanceID("00000000-0000-4000-8000-" + padHex(string(profileID))), nil
}

// padHex produces a 12-char hex suffix from s (truncated or zero-padded).
func padHex(s string) string {
	b := []byte("000000000000")
	for i, c := range []byte(s) {
		if i >= 12 {
			break
		}
		b[i] = c
	}
	return string(b)
}

// NopAgentProcessSupervisor is a no-op implementation used until a real
// process manager is wired. Terminate is a silent no-op (returns nil).
type NopAgentProcessSupervisor struct{}

func (NopAgentProcessSupervisor) Spawn(_ context.Context, profile agentregistry.AgentProfile) (agentregistry.InstanceID, error) {
	// Deterministic UUID-shaped ID derived from profile, mirroring
	// NopAgentSessionPort — no process is actually launched.
	return agentregistry.InstanceID("00000000-0000-4000-8000-" + padHex(string(profile.ID))), nil
}

func (NopAgentProcessSupervisor) Terminate(_ context.Context, _ agentregistry.InstanceID) error {
	return nil
}

func (NopAgentProcessSupervisor) IsAlive(_ context.Context, _ agentregistry.InstanceID) (bool, error) {
	return false, nil
}

func (NopAgentProcessSupervisor) ListManaged(_ context.Context) ([]ManagedInstance, error) {
	return nil, nil
}

// PortAllocator reserves a TCP port for a spawned agent process to bind.
// Defined as an interface (not a bare net.Listen call inline in the
// scheduler) so AgentSchedulerService's tests can inject a deterministic
// fake instead of opening real sockets (CD-A2A-PORT-ALLOCATOR).
type PortAllocator interface {
	// Allocate reserves a free TCP port and returns its number. There is a
	// TOCTOU window between the number being returned here and the spawned
	// process actually binding it — another process (inside or outside
	// ukar-core) could claim it first. This is a best-effort local-runner
	// allocation, the same class of guarantee as any dev-tooling
	// "find a free port" helper, not an atomic reservation.
	Allocate(ctx context.Context) (int, error)
}

var _ PortAllocator = OSPortAllocator{}

// OSPortAllocator implements PortAllocator by asking the OS for an
// ephemeral port on loopback via net.Listen("127.0.0.1:0") and immediately
// releasing it. Bound to loopback (not ":0"/all-interfaces) to avoid
// exposing the ephemeral listener beyond localhost and the associated
// macOS firewall prompt, matching every spawned agent process being a
// local-only concern.
type OSPortAllocator struct{}

func (OSPortAllocator) Allocate(_ context.Context) (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("agentregistry: allocate port: %w", err)
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("agentregistry: allocate port: unexpected listener address type %T", l.Addr())
	}
	return addr.Port, nil
}

// AgentDeliveryPort publishes and receives A2A messages for an agent instance.
// envelopeJSON carries the full MessageEnvelope JSON for structured sends (CD-907);
// nil for legacy plain-text sends.
type AgentDeliveryPort interface {
	Deliver(ctx context.Context, instanceID agentregistry.InstanceID, payload string, envelopeJSON []byte) error
	Subscribe(instanceID agentregistry.InstanceID) (<-chan string, error)
}

// NopAgentDeliveryPort discards all deliveries and returns a closed channel.
type NopAgentDeliveryPort struct{}

func (NopAgentDeliveryPort) Deliver(_ context.Context, _ agentregistry.InstanceID, _ string, _ []byte) error {
	return nil
}

func (NopAgentDeliveryPort) Subscribe(_ agentregistry.InstanceID) (<-chan string, error) {
	ch := make(chan string)
	close(ch)
	return ch, nil
}
