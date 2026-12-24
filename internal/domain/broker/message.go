package broker

import "time"

// Message is an immutable value object representing a single event published to a topic.
// All fields are unexported; access is via getters. Construction goes through NewMessage.
type Message struct {
	id          string
	topicName   string
	payload     []byte
	headers     map[string]string
	seq         uint64
	occurredAt  time.Time
}

// NewMessage constructs a validated, immutable Message.
// payload is copied so the caller cannot mutate the stored slice.
// headers are shallow-copied; values are expected to be plain strings.
func NewMessage(id, topicName string, payload []byte, headers map[string]string, seq uint64, occurredAt time.Time) (Message, error) {
	if id == "" {
		return Message{}, ErrEmptyID
	}
	if topicName == "" {
		return Message{}, ErrInvalidTopicName
	}
	if seq == 0 {
		return Message{}, ErrInvalidSeq
	}

	copied := make([]byte, len(payload))
	copy(copied, payload)

	h := make(map[string]string, len(headers))
	for k, v := range headers {
		h[k] = v
	}

	return Message{
		id:         id,
		topicName:  topicName,
		payload:    copied,
		headers:    h,
		seq:        seq,
		occurredAt: occurredAt,
	}, nil
}

func (m Message) ID() string                  { return m.id }
func (m Message) TopicName() string           { return m.topicName }
func (m Message) Seq() uint64                 { return m.seq }
func (m Message) OccurredAt() time.Time       { return m.occurredAt }

// Payload returns a copy of the raw payload bytes.
func (m Message) Payload() []byte {
	out := make([]byte, len(m.payload))
	copy(out, m.payload)
	return out
}

// Headers returns a shallow copy of the header map.
func (m Message) Headers() map[string]string {
	out := make(map[string]string, len(m.headers))
	for k, v := range m.headers {
		out[k] = v
	}
	return out
}
