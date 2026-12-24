package workspacehealth

import (
	"testing"
	"time"
)

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

func TestCB_ClosedToOpen_AfterThreshold(t *testing.T) {
	cb := NewCircuitBreaker("ws-1")
	cb.Clock = fixedClock(time.Unix(1000, 0))

	fail := ProbeResult{Name: "probe", Status: StatusDegraded}
	for i := 0; i < defaultThreshold-1; i++ {
		if changed := cb.Record(fail); changed {
			t.Fatalf("should not open before threshold, iteration %d", i)
		}
		if cb.State != CBClosed {
			t.Fatalf("expected CLOSED before threshold, got %s", cb.State)
		}
	}
	if changed := cb.Record(fail); !changed {
		t.Fatal("expected state change on threshold hit")
	}
	if cb.State != CBOpen {
		t.Fatalf("expected OPEN after threshold, got %s", cb.State)
	}
}

func TestCB_AllowProbe_FalseWhenOpen(t *testing.T) {
	cb := NewCircuitBreaker("ws-2")
	cb.Clock = fixedClock(time.Unix(1000, 0))

	fail := ProbeResult{Status: StatusDegraded}
	for i := 0; i < defaultThreshold; i++ {
		cb.Record(fail)
	}
	if cb.AllowProbe() {
		t.Fatal("expected AllowProbe()=false when OPEN")
	}
}

func TestCB_AllowProbe_TrueWhenClosed(t *testing.T) {
	cb := NewCircuitBreaker("ws-3")
	if !cb.AllowProbe() {
		t.Fatal("expected AllowProbe()=true when CLOSED")
	}
}

func TestCB_TryAutoReset_OpenToHalfOpen(t *testing.T) {
	now := time.Unix(1000, 0)
	cb := NewCircuitBreaker("ws-4")
	cb.Clock = fixedClock(now)

	fail := ProbeResult{Status: StatusDegraded}
	for i := 0; i < defaultThreshold; i++ {
		cb.Record(fail)
	}
	if cb.State != CBOpen {
		t.Fatal("precondition: expected OPEN")
	}

	// before TTL — no transition
	if cb.TryAutoReset(now.Add(10 * time.Second)) {
		t.Fatal("should not reset before TTL")
	}

	// at TTL — transition to HALF_OPEN
	if !cb.TryAutoReset(now.Add(defaultResetTimeout)) {
		t.Fatal("expected transition to HALF_OPEN at TTL")
	}
	if cb.State != CBHalfOpen {
		t.Fatalf("expected HALF_OPEN, got %s", cb.State)
	}
	if !cb.AllowProbe() {
		t.Fatal("expected AllowProbe()=true when HALF_OPEN")
	}
}

func TestCB_HalfOpenSuccess_ClosesBreaker(t *testing.T) {
	now := time.Unix(1000, 0)
	cb := NewCircuitBreaker("ws-5")
	cb.Clock = fixedClock(now)

	fail := ProbeResult{Status: StatusDegraded}
	for i := 0; i < defaultThreshold; i++ {
		cb.Record(fail)
	}
	cb.TryAutoReset(now.Add(defaultResetTimeout))

	ok := ProbeResult{Status: StatusHealthy}
	if changed := cb.Record(ok); !changed {
		t.Fatal("expected state change on HALF_OPEN success")
	}
	if cb.State != CBClosed {
		t.Fatalf("expected CLOSED after HALF_OPEN success, got %s", cb.State)
	}
	if cb.Failures != 0 {
		t.Fatalf("expected failures=0 after close, got %d", cb.Failures)
	}
}

func TestCB_HalfOpenFailure_ReopensBreaker(t *testing.T) {
	now := time.Unix(1000, 0)
	cb := NewCircuitBreaker("ws-6")
	cb.Clock = fixedClock(now)

	fail := ProbeResult{Status: StatusDegraded}
	for i := 0; i < defaultThreshold; i++ {
		cb.Record(fail)
	}
	cb.TryAutoReset(now.Add(defaultResetTimeout))

	if changed := cb.Record(fail); !changed {
		t.Fatal("expected state change on HALF_OPEN failure")
	}
	if cb.State != CBOpen {
		t.Fatalf("expected OPEN after HALF_OPEN failure, got %s", cb.State)
	}
}

func TestCB_SuccessInClosed_ResetsFailureCount(t *testing.T) {
	cb := NewCircuitBreaker("ws-7")
	cb.Clock = fixedClock(time.Unix(1000, 0))

	fail := ProbeResult{Status: StatusDegraded}
	cb.Record(fail)
	cb.Record(fail) // 2 failures, below threshold

	ok := ProbeResult{Status: StatusHealthy}
	if changed := cb.Record(ok); changed {
		t.Fatal("success in CLOSED should not change state")
	}
	if cb.Failures != 0 {
		t.Fatalf("expected failures reset to 0, got %d", cb.Failures)
	}
}

func TestCB_TryAutoReset_NoOp_WhenClosed(t *testing.T) {
	cb := NewCircuitBreaker("ws-8")
	if cb.TryAutoReset(time.Now().Add(time.Hour)) {
		t.Fatal("TryAutoReset should be no-op when CLOSED")
	}
}
