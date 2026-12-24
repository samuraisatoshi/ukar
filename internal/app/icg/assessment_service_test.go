package icgapp_test

import (
	"context"
	"testing"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// assessFakeStore extends fakeStore with a real in-memory assessment map.
type assessFakeStore struct {
	*fakeStore
	assessments map[string]icg.Assessment
}

func newAssessFakeStore() *assessFakeStore {
	return &assessFakeStore{
		fakeStore:   newFakeStore(),
		assessments: map[string]icg.Assessment{},
	}
}

func (s *assessFakeStore) UpsertAssessment(_ context.Context, a icg.Assessment) error {
	s.assessments[a.Env] = a
	return nil
}

func (s *assessFakeStore) GetAssessment(_ context.Context, _, env string) (icg.Assessment, error) {
	a, ok := s.assessments[env]
	if !ok {
		return icg.Assessment{}, icg.ErrAssessmentNotFound
	}
	return a, nil
}

func (s *assessFakeStore) ListActiveAssessments(_ context.Context) ([]icg.Assessment, error) {
	var out []icg.Assessment
	for _, a := range s.assessments {
		if a.Active {
			out = append(out, a)
		}
	}
	return out, nil
}

func TestScheduleAssessment_CreateAndRetrieve(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	a, err := svc.ScheduleAssessment(context.Background(), testWorkspaceID, "dev", 60, false)
	if err != nil {
		t.Fatalf("ScheduleAssessment: %v", err)
	}
	if a.Env != "dev" {
		t.Errorf("want env=dev, got %q", a.Env)
	}
	if a.IntervalMinutes != 60 {
		t.Errorf("want interval=60, got %d", a.IntervalMinutes)
	}
	if !a.Active {
		t.Error("want active=true")
	}
	if a.NextRunAt.IsZero() {
		t.Error("want next_run_at set")
	}
}

func TestAssessmentStatus_NotFound(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	_, err := svc.AssessmentStatus(context.Background(), testWorkspaceID, "prod")
	if err == nil {
		t.Fatal("want ErrAssessmentNotFound, got nil")
	}
}

func TestAssessmentStatus_Found(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	if _, err := svc.ScheduleAssessment(context.Background(), testWorkspaceID, "staging", 30, false); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	a, err := svc.AssessmentStatus(context.Background(), testWorkspaceID, "staging")
	if err != nil {
		t.Fatalf("AssessmentStatus: %v", err)
	}
	if a.IntervalMinutes != 30 {
		t.Errorf("want 30, got %d", a.IntervalMinutes)
	}
}

func TestRunDueAssessments_FiresDueEntry(t *testing.T) {
	store := newAssessFakeStore()
	// Pre-seed a due assessment (next_run_at in the past).
	past := time.Now().Add(-2 * time.Minute)
	store.assessments["dev"] = icg.Assessment{
		WorkspaceID:     testWorkspaceID,
		Env:             "dev",
		IntervalMinutes: 60,
		NextRunAt:       past,
		Active:          true,
	}

	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.RunDueAssessments(context.Background())

	a, err := store.GetAssessment(context.Background(), testWorkspaceID, "dev")
	if err != nil {
		t.Fatalf("GetAssessment after run: %v", err)
	}
	if !a.NextRunAt.After(past) {
		t.Errorf("want next_run_at advanced beyond %v, got %v", past, a.NextRunAt)
	}
	if a.LastRunAt == nil {
		t.Error("want last_run_at set after run")
	}
}

func TestRunDueAssessments_SkipsFutureEntry(t *testing.T) {
	store := newAssessFakeStore()
	future := time.Now().Add(10 * time.Minute)
	store.assessments["prod"] = icg.Assessment{
		WorkspaceID:     testWorkspaceID,
		Env:             "prod",
		IntervalMinutes: 30,
		NextRunAt:       future,
		Active:          true,
	}

	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.RunDueAssessments(context.Background())

	// next_run_at must remain unchanged (not yet due).
	a, _ := store.GetAssessment(context.Background(), testWorkspaceID, "prod")
	if !a.NextRunAt.Equal(future) {
		t.Errorf("want next_run_at unchanged (%v), got %v", future, a.NextRunAt)
	}
}

func TestRunDueAssessments_NoViolationsGateStaysOpen(t *testing.T) {
	store := newAssessFakeStore()
	store.assessments["dev"] = icg.Assessment{
		WorkspaceID:     testWorkspaceID,
		Env:             "dev",
		IntervalMinutes: 60,
		NextRunAt:       time.Now().Add(-time.Minute),
		Active:          true,
	}

	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.RunDueAssessments(context.Background())

	// No policies → 0 violations → gate should remain open (default).
	gate, _ := store.GetGate(context.Background(), testWorkspaceID, "dev")
	if gate.Status == icg.GateClosed {
		t.Error("want gate open when no violations found")
	}
}

// ─── T05: gate auto-reopen via ComplianceEval ─────────────────────────────────

func TestComplianceEval_AutoReopensClosedGate(t *testing.T) {
	store := newAssessFakeStore()
	store.gate = icg.Gate{WorkspaceID: testWorkspaceID, Env: "dev", Status: icg.GateClosed, BlockedReason: "prior ticker violation"}
	svc := icgapp.NewService(store, &fakePolicyStore{})

	if _, err := svc.ComplianceEval(context.Background(), testWorkspaceID, "test-sid", "dev", ""); err != nil {
		t.Fatalf("ComplianceEval: %v", err)
	}
	gate, _ := store.GetGate(context.Background(), testWorkspaceID, "dev")
	if gate.Status != icg.GateOpen {
		t.Errorf("want gate=open after 0-violation eval (auto-reopen), got %q", gate.Status)
	}
}

func TestComplianceEval_GateAlreadyOpen_RemainsOpen(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	if _, err := svc.ComplianceEval(context.Background(), testWorkspaceID, "test-sid", "dev", ""); err != nil {
		t.Fatalf("ComplianceEval: %v", err)
	}
	gate, _ := store.GetGate(context.Background(), testWorkspaceID, "dev")
	if gate.Status != icg.GateOpen {
		t.Errorf("want gate=open (unchanged), got %q", gate.Status)
	}
}

func TestScheduleAssessment_Idempotent(t *testing.T) {
	store := newAssessFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})

	a1, _ := svc.ScheduleAssessment(context.Background(), testWorkspaceID, "staging", 60, false)
	a2, _ := svc.ScheduleAssessment(context.Background(), testWorkspaceID, "staging", 60, false)

	// Repeated scheduling must not create duplicate entries.
	if a1.Env != a2.Env {
		t.Errorf("env mismatch: %s vs %s", a1.Env, a2.Env)
	}
	count := 0
	for env := range store.assessments {
		if env == "staging" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("want 1 assessment for staging, got %d", count)
	}
}
