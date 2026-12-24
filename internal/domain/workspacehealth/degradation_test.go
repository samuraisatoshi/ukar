package workspacehealth

import (
	"testing"
	"time"
)

var testNow = time.Unix(2000, 0)

func TestDetectTransition_HealthyToDegraded(t *testing.T) {
	ev := DetectTransition("ws-1", StatusHealthy, StatusDegraded, testNow)
	if ev == nil {
		t.Fatal("expected event for HEALTHY→DEGRADED")
	}
	if ev.FromStatus != StatusHealthy || ev.ToStatus != StatusDegraded {
		t.Fatalf("unexpected statuses: %s→%s", ev.FromStatus, ev.ToStatus)
	}
	if ev.WorkspaceID != "ws-1" {
		t.Fatalf("unexpected workspace: %s", ev.WorkspaceID)
	}
}

func TestDetectTransition_DegradedToHealthy(t *testing.T) {
	ev := DetectTransition("ws-2", StatusDegraded, StatusHealthy, testNow)
	if ev == nil {
		t.Fatal("expected event for DEGRADED→HEALTHY")
	}
}

func TestDetectTransition_SameStatus_NoEvent(t *testing.T) {
	if ev := DetectTransition("ws-3", StatusHealthy, StatusHealthy, testNow); ev != nil {
		t.Fatal("expected nil when status unchanged")
	}
	if ev := DetectTransition("ws-3", StatusDegraded, StatusDegraded, testNow); ev != nil {
		t.Fatal("expected nil when degraded→degraded")
	}
}

func TestDetectTransition_OccurredAt(t *testing.T) {
	ev := DetectTransition("ws-4", StatusHealthy, StatusDegraded, testNow)
	if !ev.OccurredAt.Equal(testNow) {
		t.Fatalf("expected OccurredAt=%v, got %v", testNow, ev.OccurredAt)
	}
}

func TestDetectTransition_UnknownStatus(t *testing.T) {
	ev := DetectTransition("ws-5", StatusUnknown, StatusDegraded, testNow)
	if ev == nil {
		t.Fatal("expected event for UNKNOWN→DEGRADED")
	}
}
