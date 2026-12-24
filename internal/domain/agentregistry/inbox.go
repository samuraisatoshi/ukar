package agentregistry

import (
	"context"
	"encoding/json"
	"time"
)

// InboxMessage is a durable A2A message awaiting consumption by an instance (CD-753).
// Envelope carries the full MessageEnvelope JSON when the sender used structured
// send (CD-907); nil for legacy plain-text sends.
type InboxMessage struct {
	ID        string          `json:"id"`
	Seq       int64           `json:"seq"`
	Payload   string          `json:"payload"`
	Sender    string          `json:"sender,omitempty"`
	Envelope  json.RawMessage `json:"envelope,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// InboxPort persists and drains durable A2A messages so delivery survives when
// the recipient has no live broker subscriber (CD-753). Drain marks messages
// acked atomically with the read, so concurrent drains never return a message
// twice (Atomic-drain invariant of FS-CD753).
type InboxPort interface {
	// Append persists a message for instanceID (unacked). envelopeJSON may be nil
	// for legacy plain-text sends; non-nil stores the full MessageEnvelope (CD-907).
	Append(ctx context.Context, instanceID InstanceID, seq uint64, payload string, envelopeJSON []byte) error
	// DrainPending returns unacked messages for instanceID in seq order and marks
	// them acked atomically.
	DrainPending(ctx context.Context, instanceID InstanceID) ([]InboxMessage, error)
}
