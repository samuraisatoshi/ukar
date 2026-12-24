package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domainbroker "github.com/samuraisatoshi/ukar/internal/domain/broker"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/google/uuid"
)

const swarmTopicPrefix = "swarm.events."

type swarmEventDTO struct {
	ID       string `json:"id"`
	WorkerID string `json:"workerId"`
	RunID    string `json:"runId,omitempty"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	CardRef  string `json:"cardRef,omitempty"`
	Tail     string `json:"tail,omitempty"`
	TailAt   int64  `json:"tailAt,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Err      string `json:"err,omitempty"`
}

// SwarmBrokerEmitter implements swarm.SwarmEmitter over BrokerEngine.
// Live subscriptions are served by an inner InMemoryEmitter for zero-latency
// delivery; each Emit also publishes to swarm.events.{workerID} for durability.
type SwarmBrokerEmitter struct {
	engine  *appbroker.BrokerEngine
	inner   *swarm.InMemoryEmitter
	counter atomic.Uint64
}

// NewSwarmBrokerEmitter constructs a SwarmBrokerEmitter backed by engine.
func NewSwarmBrokerEmitter(engine *appbroker.BrokerEngine) *SwarmBrokerEmitter {
	return &SwarmBrokerEmitter{engine: engine, inner: swarm.NewInMemoryEmitter()}
}

func (e *SwarmBrokerEmitter) ensureTopic(workerID swarm.WorkerID) error {
	id := swarmTopicPrefix + workerID.String()
	t, err := domainbroker.NewTopic(id, "swarm", domainbroker.TopicConfig{}, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("swarm broker: new topic: %w", err)
	}
	if regErr := e.engine.RegisterTopic(t); regErr != nil && regErr != appbroker.ErrTopicExists {
		return fmt.Errorf("swarm broker: register topic: %w", regErr)
	}
	return nil
}

// Emit delivers event via the inner emitter and publishes to the broker.
func (e *SwarmBrokerEmitter) Emit(ctx context.Context, event swarm.SwarmEvent) error {
	if err := e.inner.Emit(ctx, event); err != nil {
		return err
	}
	if err := e.ensureTopic(event.WorkerID); err != nil {
		return err
	}
	payload, err := json.Marshal(swarmEventDTO{
		ID:       event.ID,
		WorkerID: event.WorkerID.String(),
		RunID:    event.RunID,
		At:       event.At,
		Kind:     string(event.Kind),
		CardRef:  event.CardRef.String(),
		Tail:     event.Activity.Tail,
		TailAt:   event.Activity.At,
		Reason:   event.Reason,
		Err:      event.Err,
	})
	if err != nil {
		return fmt.Errorf("swarm broker: marshal: %w", err)
	}
	seq := e.counter.Add(1)
	msg, err := domainbroker.NewMessage(
		uuid.New().String(),
		swarmTopicPrefix+event.WorkerID.String(),
		payload, nil, seq, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("swarm broker: build message: %w", err)
	}
	return e.engine.Publish(msg)
}

// Subscribe delegates to the inner InMemoryEmitter for zero-latency delivery.
func (e *SwarmBrokerEmitter) Subscribe(workerID swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return e.inner.Subscribe(workerID)
}

// Close shuts down the inner emitter and all subscriber channels.
func (e *SwarmBrokerEmitter) Close() { e.inner.Close() }
