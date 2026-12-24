package broker

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)

const defaultMessageTTLForDLQ = 72 * time.Hour

// MessageHandler is the function signature for message consumers.
// It receives a MessageContext and must call Ack() or Nack() before returning
// (or the runtime auto-nacks after ackDeadline).
type MessageHandler func(ctx context.Context, mc *MessageContext)

// MessageContext wraps a Message delivery and its acknowledgment state.
// Exactly one of Ack() or Nack() must be called; subsequent calls are no-ops.
type MessageContext struct {
	Message domain.Message
	acked   atomic.Int32 // 0=pending, 1=acked, 2=nacked
	reason  string
	doneCh  chan struct{}
}

func newMessageContext(msg domain.Message) *MessageContext {
	return &MessageContext{
		Message: msg,
		doneCh:  make(chan struct{}, 1),
	}
}

// Ack marks the message as successfully processed.
func (mc *MessageContext) Ack() {
	if mc.acked.CompareAndSwap(0, 1) {
		mc.doneCh <- struct{}{}
	}
}

// Nack marks the message as failed with an optional reason.
func (mc *MessageContext) Nack(reason string) {
	if mc.acked.CompareAndSwap(0, 2) {
		mc.reason = reason
		mc.doneCh <- struct{}{}
	}
}

func (mc *MessageContext) isAcked() bool { return mc.acked.Load() == 1 }

// AckProtocolConfig holds per-topic retry and deadline settings.
type AckProtocolConfig struct {
	MaxRetries  int
	AckDeadline time.Duration
	DLQTopic    string // optional: override DLQ topic name (default: "<topicID>.dlq")
}

// AckProtocol wraps a MessageHandler with deadline enforcement, retry logic,
// and DLQ routing. It is applied by ConsumeWithAck.
type AckProtocol struct {
	cfg   AckProtocolConfig
	dlq   DLQRepo
	clock domain.Clock
}

// NewAckProtocol constructs an AckProtocol.
func NewAckProtocol(cfg AckProtocolConfig, dlq DLQRepo, clock domain.Clock) *AckProtocol {
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 3
	}
	if cfg.AckDeadline <= 0 {
		cfg.AckDeadline = 30 * time.Second
	}
	return &AckProtocol{cfg: cfg, dlq: dlq, clock: clock}
}

// Deliver runs the handler for msg, enforcing the ack deadline and retry limit.
// On final failure the message is sent to the DLQ.
// Returns the last error (ErrDLQFull if the DLQ is full on the last retry).
func (ap *AckProtocol) Deliver(ctx context.Context, handler MessageHandler, msg domain.Message) error {
	for attempt := 1; attempt <= ap.cfg.MaxRetries; attempt++ {
		mc := newMessageContext(msg)

		handlerCtx, cancel := context.WithTimeout(ctx, ap.cfg.AckDeadline)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					mc.Nack(fmt.Sprintf("panic: %v", r))
				}
			}()
			handler(handlerCtx, mc)
		}()

		select {
		case <-mc.doneCh:
			cancel()
		case <-handlerCtx.Done():
			cancel()
			mc.Nack("deadline exceeded")
		}

		if mc.isAcked() {
			return nil
		}

		if attempt == ap.cfg.MaxRetries {
			return ap.sendToDLQ(msg, mc.reason, attempt)
		}
	}
	return nil
}

func (ap *AckProtocol) sendToDLQ(msg domain.Message, reason string, attempts int) error {
	topicID := msg.TopicName()
	if ap.cfg.DLQTopic != "" {
		topicID = ap.cfg.DLQTopic
	} else {
		topicID = topicID + ".dlq"
	}
	id := msg.ID() + ".dlq"
	dl, err := domain.NewDeadLetter(id, topicID, msg, reason, attempts, defaultMessageTTLForDLQ, ap.clock)
	if err != nil {
		return err
	}
	return ap.dlq.Append(dl)
}
