package agentregistry

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	domainbroker "github.com/samuraisatoshi/ukar/internal/domain/broker"
	"github.com/google/uuid"
)

const agentTaskTopicPrefix = "agent.tasks."

func topicForInstance(id domainagent.InstanceID) string {
	return agentTaskTopicPrefix + string(id)
}

// BrokerSessionPort implements AgentSessionPort by registering a dedicated
// broker topic (agent.tasks.{instanceID}) for every spawned agent instance.
type BrokerSessionPort struct {
	engine *appbroker.BrokerEngine
}

func NewBrokerSessionPort(engine *appbroker.BrokerEngine) *BrokerSessionPort {
	return &BrokerSessionPort{engine: engine}
}

// CreateSession derives a deterministic InstanceID from profileID (UUID v5)
// and ensures topic agent.tasks.{instanceID} exists in the broker.
// Idempotent: ErrTopicExists from RegisterTopic is silently accepted.
func (p *BrokerSessionPort) CreateSession(_ context.Context, profileID domainagent.AgentProfileID, _ string) (domainagent.InstanceID, error) {
	instanceID := domainagent.InstanceID(uuid.NewSHA1(uuid.NameSpaceDNS, []byte(string(profileID))).String())
	topic, err := domainbroker.NewTopic(topicForInstance(instanceID), "agent-registry", domainbroker.TopicConfig{}, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("broker session port: create topic: %w", err)
	}
	if regErr := p.engine.RegisterTopic(topic); regErr != nil && regErr != appbroker.ErrTopicExists {
		return "", fmt.Errorf("broker session port: register topic: %w", regErr)
	}
	return instanceID, nil
}

// BrokerDeliveryPort implements AgentDeliveryPort by persisting to the durable
// inbox (CD-753) and publishing to the instance's dedicated broker topic.
type BrokerDeliveryPort struct {
	engine  *appbroker.BrokerEngine
	inbox   domainagent.InboxPort // optional; nil disables durable persistence
	counter atomic.Uint64
}

func NewBrokerDeliveryPort(engine *appbroker.BrokerEngine) *BrokerDeliveryPort {
	return &BrokerDeliveryPort{engine: engine}
}

// NewBrokerDeliveryPortWithInbox wires a durable inbox so a message survives even
// when the recipient has no live subscriber (CD-753).
func NewBrokerDeliveryPortWithInbox(engine *appbroker.BrokerEngine, inbox domainagent.InboxPort) *BrokerDeliveryPort {
	return &BrokerDeliveryPort{engine: engine, inbox: inbox}
}

// Deliver persists payload to the durable inbox (when configured) and publishes
// it on topic agent.tasks.{instanceID}. Persisting first ensures no message is
// delivered without being recoverable (Durability invariant, FS-CD753).
func (p *BrokerDeliveryPort) Deliver(ctx context.Context, instanceID domainagent.InstanceID, payload string, envelopeJSON []byte) error {
	seq := p.counter.Add(1)
	if p.inbox != nil {
		if err := p.inbox.Append(ctx, instanceID, seq, payload, envelopeJSON); err != nil {
			return fmt.Errorf("broker delivery port: inbox append: %w", err)
		}
	}
	msg, err := domainbroker.NewMessage(
		uuid.New().String(),
		topicForInstance(instanceID),
		[]byte(payload),
		nil,
		seq,
		time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("broker delivery port: build message: %w", err)
	}
	// Ensure the topic exists before publishing: a message addressed to a session
	// that never had a live subscriber (idle target, CD-765) would otherwise hit
	// ErrTopicNotFound and fail the whole Deliver — even though the durable inbox
	// append above already succeeded. Idempotent (ErrTopicExists accepted).
	if topic, terr := domainbroker.NewTopic(topicForInstance(instanceID), "agent-registry", domainbroker.TopicConfig{}, time.Now().UTC()); terr == nil {
		if regErr := p.engine.RegisterTopic(topic); regErr != nil && regErr != appbroker.ErrTopicExists {
			return fmt.Errorf("broker delivery port: ensure topic: %w", regErr)
		}
	}
	if err := p.engine.Publish(msg); err != nil {
		return fmt.Errorf("broker delivery port: publish: %w", err)
	}
	return nil
}

// Subscribe returns a string channel of payloads from the instance's broker topic.
// The subID is derived from instanceID (one subscriber per instance assumption).
func (p *BrokerDeliveryPort) Subscribe(instanceID domainagent.InstanceID) (<-chan string, error) {
	// Ensure the topic exists: an idle-wake SSE subscriber (CD-756) may connect
	// before any agent.spawn registered agent.tasks.{instanceID}. Idempotent —
	// ErrTopicExists is accepted (same pattern as CreateSession).
	topic, terr := domainbroker.NewTopic(topicForInstance(instanceID), "agent-registry", domainbroker.TopicConfig{}, time.Now().UTC())
	if terr != nil {
		return nil, fmt.Errorf("broker delivery port: ensure topic: %w", terr)
	}
	if regErr := p.engine.RegisterTopic(topic); regErr != nil && regErr != appbroker.ErrTopicExists {
		return nil, fmt.Errorf("broker delivery port: register topic: %w", regErr)
	}
	subID := "agent-recv-" + string(instanceID)
	msgCh, err := p.engine.Subscribe(topicForInstance(instanceID), subID)
	if err != nil {
		return nil, fmt.Errorf("broker delivery port: subscribe: %w", err)
	}
	out := make(chan string, 64)
	go func() {
		defer close(out)
		for msg := range msgCh {
			out <- string(msg.Payload())
		}
	}()
	return out, nil
}
