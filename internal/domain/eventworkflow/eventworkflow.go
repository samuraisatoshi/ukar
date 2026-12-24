package eventworkflow

import "fmt"

// Topic is a Pub/Sub topic declaration entity.
type Topic struct {
	Key       string
	Name      string
	Publisher string
	Subscriber string
	DlqTopic  string
}

// Validate returns an error if the topic is structurally invalid.
func (t Topic) Validate() error {
	if t.Key == "" {
		return fmt.Errorf("eventworkflow: Topic: key is required")
	}
	if t.Publisher == "" {
		return fmt.Errorf("eventworkflow: Topic %q: publisher is required", t.Key)
	}
	if t.Subscriber == "" {
		return fmt.Errorf("eventworkflow: Topic %q: subscriber is required", t.Key)
	}
	return nil
}

// HasDlq reports whether a DLQ is configured for this topic.
func (t Topic) HasDlq() bool { return t.DlqTopic != "" }

// Subscription is a Pub/Sub push subscription entity.
type Subscription struct {
	Key                string
	Topic              string
	Type               SubscriptionType
	Endpoint           string
	AckDeadlineSeconds int
	RetryPolicy        *RetryPolicy
	Oidc               *OidcConfig
	Dlq                *DlqPolicy
}

// Validate returns an error if the subscription is structurally invalid.
func (s Subscription) Validate() error {
	if s.Key == "" {
		return fmt.Errorf("eventworkflow: Subscription: key is required")
	}
	if s.Topic == "" {
		return fmt.Errorf("eventworkflow: Subscription %q: topic is required", s.Key)
	}
	if s.Endpoint == "" {
		return fmt.Errorf("eventworkflow: Subscription %q: endpoint is required", s.Key)
	}
	if s.AckDeadlineSeconds < 10 || s.AckDeadlineSeconds > 600 {
		return fmt.Errorf("eventworkflow: Subscription %q: ackDeadlineSeconds must be 10–600", s.Key)
	}
	return nil
}

// HasOidc reports whether OIDC is configured.
func (s Subscription) HasOidc() bool { return s.Oidc != nil }

// HasDlq reports whether a DLQ policy is configured.
func (s Subscription) HasDlq() bool { return s.Dlq != nil }

// EventWorkflow is the aggregate root for an event-driven processing pipeline.
//
// INV-1: each Topic key is unique within the aggregate
// INV-2: each Subscription key is unique within the aggregate
// INV-3: Invariant types must all be valid InvariantType values
type EventWorkflow struct {
	ID               string
	Name             string
	Description      string
	Version          string
	Session          *SessionSpec
	SessionOwnership *SessionOwnership
	Stages           []PipelineStage
	Topics           []Topic
	Subscriptions    []Subscription
	Invariants       []Invariant
	CreatedAt        string
	UpdatedAt        string
}

// AddTopic appends a topic, returning an error if the key already exists.
func (w *EventWorkflow) AddTopic(t Topic) error {
	if err := t.Validate(); err != nil {
		return err
	}
	for _, existing := range w.Topics {
		if existing.Key == t.Key {
			return fmt.Errorf("eventworkflow: topic key %q already exists", t.Key)
		}
	}
	w.Topics = append(w.Topics, t)
	return nil
}

// AddSubscription appends a subscription, returning an error if the key exists.
func (w *EventWorkflow) AddSubscription(s Subscription) error {
	if err := s.Validate(); err != nil {
		return err
	}
	for _, existing := range w.Subscriptions {
		if existing.Key == s.Key {
			return fmt.Errorf("eventworkflow: subscription key %q already exists", s.Key)
		}
	}
	w.Subscriptions = append(w.Subscriptions, s)
	return nil
}

// ValidateInvariants checks all declared invariants and structural rules.
// Returns a slice of error strings (empty = valid).
func (w *EventWorkflow) ValidateInvariants() []string {
	var errs []string

	// INV-1: unique topic keys
	topicKeys := make(map[string]bool)
	for _, t := range w.Topics {
		if topicKeys[t.Key] {
			errs = append(errs, fmt.Sprintf("duplicate topic key %q", t.Key))
		}
		topicKeys[t.Key] = true
	}

	// INV-2: unique subscription keys
	subKeys := make(map[string]bool)
	for _, s := range w.Subscriptions {
		if subKeys[s.Key] {
			errs = append(errs, fmt.Sprintf("duplicate subscription key %q", s.Key))
		}
		subKeys[s.Key] = true
	}

	// INV-3: valid invariant types
	for _, inv := range w.Invariants {
		if !inv.Type.Valid() {
			errs = append(errs, fmt.Sprintf("unknown invariant type %q", inv.Type))
		}
	}

	// SingleSubscriber: each topic has ≤1 push subscriber
	if w.hasInvariant(InvariantSingleSubscriber) {
		topicSubCount := make(map[string]int)
		for _, s := range w.Subscriptions {
			topicSubCount[s.Topic]++
		}
		for topic, count := range topicSubCount {
			if count > 1 {
				errs = append(errs, fmt.Sprintf("SingleSubscriber violated: topic %q has %d subscriptions", topic, count))
			}
		}
	}

	return errs
}

func (w *EventWorkflow) hasInvariant(t InvariantType) bool {
	for _, inv := range w.Invariants {
		if inv.Type == t {
			return true
		}
	}
	return false
}
