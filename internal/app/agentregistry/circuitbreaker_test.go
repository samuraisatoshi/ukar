package agentregistry_test

import (
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

func newCB() *appregistry.CircuitBreakerService {
	return appregistry.NewCircuitBreakerService(testClock)
}

func TestCircuitBreaker_OpensAfter3Failures(t *testing.T) {
	cb := newCB()
	profile := domain.AgentProfileID("test-agent")

	for i := 0; i < 2; i++ {
		opened := cb.RecordFailure(profile)
		if opened {
			t.Errorf("breaker opened prematurely on failure %d", i+1)
		}
		if cb.IsOpen(profile) {
			t.Errorf("IsOpen true before threshold on failure %d", i+1)
		}
	}

	opened := cb.RecordFailure(profile)
	if !opened {
		t.Error("RecordFailure: want true (opened) on 3rd failure")
	}
	if !cb.IsOpen(profile) {
		t.Error("IsOpen: want true after 3rd failure")
	}
}

func TestCircuitBreaker_ResetsAfterTimeout(t *testing.T) {
	clk := &mutableClock{t: testClock.Now()}
	cb := appregistry.NewCircuitBreakerService(clk)
	profile := domain.AgentProfileID("reset-agent")

	cb.RecordFailure(profile)
	cb.RecordFailure(profile)
	cb.RecordFailure(profile)

	// Advance clock past reset timeout.
	clk.t = clk.t.Add(31 * time.Second)
	if cb.IsOpen(profile) {
		t.Error("want half-open (not open) after reset timeout")
	}
}

func TestCircuitBreaker_RecordSuccess_Resets(t *testing.T) {
	cb := newCB()
	profile := domain.AgentProfileID("success-agent")

	cb.RecordFailure(profile)
	cb.RecordFailure(profile)
	cb.RecordFailure(profile)
	cb.RecordSuccess(profile)

	if cb.IsOpen(profile) {
		t.Error("IsOpen: want false after RecordSuccess")
	}
}

func TestRoutingCache_ConsumeOnce(t *testing.T) {
	cache := appregistry.NewInMemoryRoutingCache()
	now := testClock.Now()
	token := appregistry.RoutingToken{
		ID:        "550e8400-e29b-41d4-a716-446655440300",
		ExpiresAt: now.Add(60 * time.Second),
	}
	cache.Store(token)

	got, err := cache.Consume(token.ID, now)
	if err != nil {
		t.Fatalf("first consume: %v", err)
	}
	if got.ID != token.ID {
		t.Errorf("token ID mismatch")
	}

	_, err = cache.Consume(token.ID, now)
	if err != appregistry.ErrInvalidRoutingToken {
		t.Errorf("second consume: want ErrInvalidRoutingToken, got %v", err)
	}
}

func TestRoutingCache_ExpiredToken(t *testing.T) {
	cache := appregistry.NewInMemoryRoutingCache()
	now := testClock.Now()
	token := appregistry.RoutingToken{
		ID:        "550e8400-e29b-41d4-a716-446655440301",
		ExpiresAt: now.Add(-1 * time.Second), // already expired
	}
	cache.Store(token)

	_, err := cache.Consume(token.ID, now)
	if err != appregistry.ErrRoutingTokenExpired {
		t.Errorf("want ErrRoutingTokenExpired, got %v", err)
	}
}

func TestRoutingCache_Purge(t *testing.T) {
	cache := appregistry.NewInMemoryRoutingCache()
	now := testClock.Now()

	cache.Store(appregistry.RoutingToken{
		ID: "550e8400-e29b-41d4-a716-446655440302", ExpiresAt: now.Add(-1 * time.Second),
	})
	cache.Store(appregistry.RoutingToken{
		ID: "550e8400-e29b-41d4-a716-446655440303", ExpiresAt: now.Add(60 * time.Second),
	})

	cache.Purge(now)

	_, err := cache.Consume("550e8400-e29b-41d4-a716-446655440302", now)
	if err != appregistry.ErrInvalidRoutingToken {
		t.Error("expired token should have been purged")
	}
	_, err = cache.Consume("550e8400-e29b-41d4-a716-446655440303", now)
	if err != nil {
		t.Errorf("valid token should survive purge: %v", err)
	}
}

// mutableClock allows advancing time in tests.
type mutableClock struct{ t time.Time }

func (c *mutableClock) Now() time.Time { return c.t }
