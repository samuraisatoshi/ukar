package eventworkflow_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/eventworkflow"
)

func TestTopic_Validate(t *testing.T) {
	t.Run("valid topic", func(t *testing.T) {
		topic := eventworkflow.Topic{
			Key:        "upload-finalized",
			Name:       "upload-finalized",
			Publisher:  "upload-svc",
			Subscriber: "worker-svc",
		}
		if err := topic.Validate(); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("missing key", func(t *testing.T) {
		topic := eventworkflow.Topic{Publisher: "svc-a", Subscriber: "svc-b"}
		if err := topic.Validate(); err == nil {
			t.Fatal("expected error for missing key")
		}
	})

	t.Run("missing publisher", func(t *testing.T) {
		topic := eventworkflow.Topic{Key: "t1", Subscriber: "svc-b"}
		if err := topic.Validate(); err == nil {
			t.Fatal("expected error for missing publisher")
		}
	})
}

func TestSubscription_Validate(t *testing.T) {
	t.Run("valid subscription", func(t *testing.T) {
		sub := eventworkflow.Subscription{
			Key:                "upload-sub",
			Topic:              "upload-finalized",
			Type:               eventworkflow.SubscriptionPush,
			Endpoint:           "https://worker-svc/events",
			AckDeadlineSeconds: 60,
		}
		if err := sub.Validate(); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("ack deadline out of range", func(t *testing.T) {
		sub := eventworkflow.Subscription{
			Key:                "sub",
			Topic:              "t1",
			Endpoint:           "https://x",
			AckDeadlineSeconds: 5,
		}
		if err := sub.Validate(); err == nil {
			t.Fatal("expected error for ackDeadlineSeconds < 10")
		}
	})
}

func TestEventWorkflow_AddTopic_DuplicateKey(t *testing.T) {
	wf := &eventworkflow.EventWorkflow{ID: "wf-1", Name: "pipeline"}
	topic := eventworkflow.Topic{Key: "t1", Publisher: "a", Subscriber: "b"}
	if err := wf.AddTopic(topic); err != nil {
		t.Fatalf("first add failed: %v", err)
	}
	if err := wf.AddTopic(topic); err == nil {
		t.Fatal("expected error for duplicate topic key")
	}
}

func TestEventWorkflow_ValidateInvariants_SingleSubscriber(t *testing.T) {
	wf := &eventworkflow.EventWorkflow{
		ID:   "wf-1",
		Name: "pipeline",
		Invariants: []eventworkflow.Invariant{
			{Type: eventworkflow.InvariantSingleSubscriber},
		},
	}
	_ = wf.AddTopic(eventworkflow.Topic{Key: "t1", Publisher: "a", Subscriber: "b"})
	_ = wf.AddSubscription(eventworkflow.Subscription{Key: "s1", Topic: "t1", Endpoint: "https://x", AckDeadlineSeconds: 30})
	_ = wf.AddSubscription(eventworkflow.Subscription{Key: "s2", Topic: "t1", Endpoint: "https://y", AckDeadlineSeconds: 30})

	errs := wf.ValidateInvariants()
	if len(errs) == 0 {
		t.Fatal("expected SingleSubscriber violation")
	}
}

func TestInvariantType_Valid(t *testing.T) {
	if !eventworkflow.InvariantSingleSubscriber.Valid() {
		t.Error("SingleSubscriber should be valid")
	}
	if eventworkflow.InvariantType("Unknown").Valid() {
		t.Error("Unknown should not be valid")
	}
}
