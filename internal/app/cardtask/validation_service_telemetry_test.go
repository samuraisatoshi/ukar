package cardtask

import (
	"context"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// fakeCardReaderVS is the minimal CardReader fake needed by ValidationService
// tests — Summary just needs to return some acceptance criteria so
// buildValidationReport has something to render.
type fakeCardReaderVS struct{ criteria []string }

func (f fakeCardReaderVS) Summary(_ context.Context, cardID string) (CardSummary, error) {
	return CardSummary{ID: cardID, Title: "t", AcceptanceCriteria: f.criteria}, nil
}

// fakeTelemetryResolver records ResolveByCardTask calls for assertions.
type fakeTelemetryResolver struct {
	calledWith struct {
		cardTaskID string
		outcome    skilltelemetry.Outcome
	}
	calls int
	err   error
}

func (f *fakeTelemetryResolver) ResolveByCardTask(_ context.Context, cardTaskID string, outcome skilltelemetry.Outcome) error {
	f.calls++
	f.calledWith.cardTaskID = cardTaskID
	f.calledWith.outcome = outcome
	return f.err
}

func newValidationServiceWithTask(task domain.CardTask) (*ValidationService, *mapTaskRepo) {
	repo := &mapTaskRepo{tasks: map[string]domain.CardTask{task.ID: task}}
	svc := NewValidationService(repo, fakeCardReaderVS{criteria: []string{"do the thing"}})
	return svc, repo
}

func TestValidate_Rejected_ResolvesTelemetryFailure(t *testing.T) {
	svc, _ := newValidationServiceWithTask(taskWith("CD-1-T01", domain.StatusDoing))
	tr := &fakeTelemetryResolver{}
	svc.SetTelemetryResolver(tr)

	_, err := svc.Validate(context.Background(), ValidateRequest{TaskID: "CD-1-T01", Approved: false, Report: "nope"})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if tr.calls != 1 {
		t.Fatalf("want 1 ResolveByCardTask call, got %d", tr.calls)
	}
	if tr.calledWith.cardTaskID != "CD-1-T01" {
		t.Errorf("want cardTaskID CD-1-T01, got %q", tr.calledWith.cardTaskID)
	}
	if tr.calledWith.outcome != skilltelemetry.OutcomeFailure {
		t.Errorf("want OutcomeFailure, got %v", tr.calledWith.outcome)
	}
}

func TestValidate_Approved_DoesNotResolveTelemetry(t *testing.T) {
	svc, _ := newValidationServiceWithTask(taskWith("CD-1-T02", domain.StatusDoing))
	tr := &fakeTelemetryResolver{}
	svc.SetTelemetryResolver(tr)

	if _, err := svc.Validate(context.Background(), ValidateRequest{TaskID: "CD-1-T02", Approved: true}); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if tr.calls != 0 {
		t.Errorf("want 0 ResolveByCardTask calls on approval, got %d", tr.calls)
	}
}

// TestValidate_Rejected_NilResolver_IsNoOp covers the nil-safe hook contract:
// ValidationService with no telemetry resolver wired behaves exactly as
// before — rejection succeeds without touching any telemetry.
func TestValidate_Rejected_NilResolver_IsNoOp(t *testing.T) {
	svc, _ := newValidationServiceWithTask(taskWith("CD-1-T03", domain.StatusDoing))
	// telemetryResolver intentionally left nil (default zero value).
	if _, err := svc.Validate(context.Background(), ValidateRequest{TaskID: "CD-1-T03", Approved: false}); err != nil {
		t.Fatalf("validate with nil resolver must not error: %v", err)
	}
}
