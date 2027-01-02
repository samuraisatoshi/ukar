package swarm

import (
	"errors"
	"testing"
	"time"
)

func TestCardClaim_IsExpired(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	active := CardClaim{ExpiresAt: now.Add(time.Minute)}
	expired := CardClaim{ExpiresAt: now}
	if active.IsExpired(now) {
		t.Fatalf("claim expiring in 1m must not be expired")
	}
	if !expired.IsExpired(now) {
		t.Fatalf("claim expiring at now must be expired")
	}
}

func TestValidateLandingGates(t *testing.T) {
	allPass := LandingGateSummary{Integrated: true, ReviewPass: true, EdgesClean: true, FormalClean: true}
	if err := ValidateLandingGates(OrgRoleExecutor, allPass); err != nil {
		t.Fatalf("executor with all 4 gates should pass: %v", err)
	}
	if err := ValidateLandingGates(OrgRoleExecutor, LandingGateSummary{Integrated: true, ReviewPass: true, EdgesClean: true}); !errors.Is(err, ErrLandingGatesFailed) {
		t.Fatalf("missing formal_clean should fail with ErrLandingGatesFailed, got %v", err)
	}
	if err := ValidateLandingGates(OrgRolePerfDemon, allPass); !errors.Is(err, ErrPerfBenchmarkRequired) {
		t.Fatalf("perf_demon without measured_benchmark should fail with ErrPerfBenchmarkRequired, got %v", err)
	}
	allPass.MeasuredBenchmark = true
	if err := ValidateLandingGates(OrgRolePerfDemon, allPass); err != nil {
		t.Fatalf("perf_demon with measured_benchmark should pass: %v", err)
	}
}
