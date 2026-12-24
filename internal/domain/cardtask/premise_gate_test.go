package cardtask_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

func TestWorkerContractHeader_ContainsCoreRules(t *testing.T) {
	for _, want := range []string{"worktree", "cardtask", "measured", "inferred", "guess", "two consecutive", "reversible", "irreversible", "real binary"} {
		if !strings.Contains(strings.ToLower(cardtask.WorkerContractHeader), want) {
			t.Fatalf("WorkerContractHeader missing %q", want)
		}
	}
}

func TestPremiseGate_SpockTrace(t *testing.T) {
	task, err := cardtask.NewCardTask("CD-1-T01", cardtask.TaskContract{
		TaskID:      "CD-1-T01",
		CardID:      "CD-1",
		CardSummary: "Verify premise gate trace",
		Unit:        cardtask.Unit{Type: cardtask.UnitClass, Name: "Gate"},
	}, time.Now())
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}

	// Failure 1 -> unlocked.
	task.RecordValidationFailure("premise-a")
	if task.ConsecutiveFailures != 1 || task.PremiseCheckRequired {
		t.Fatalf("after 1 fail: %+v", task)
	}
	if err := task.CheckRetryAllowed(); err != nil {
		t.Fatalf("after 1 fail retry should be allowed: %v", err)
	}

	// Failure 2 -> locked at premise-a.
	task.RecordValidationFailure("premise-a")
	if !task.PremiseCheckRequired || task.FailedPremiseID != "premise-a" {
		t.Fatalf("after 2 fails expected lock on premise-a, got %+v", task)
	}
	if err := task.CheckRetryAllowed(); !errors.Is(err, cardtask.ErrPremiseCheckRequired) {
		t.Fatalf("blind third retry must fail with ErrPremiseCheckRequired, got %v", err)
	}

	// Negative mutation: recycling same failed premise -> rejected.
	if err := task.VerifyRootPremise("premise-a", "measured", "same"); !errors.Is(err, cardtask.ErrPremiseRecycled) {
		t.Fatalf("recycled premise must fail with ErrPremiseRecycled, got %v", err)
	}

	// Negative mutation: non-measured evidence -> rejected.
	if err := task.VerifyRootPremise("premise-b", "guess", "maybe"); !errors.Is(err, cardtask.ErrMeasuredEvidenceRequired) {
		t.Fatalf("guess evidence must fail with ErrMeasuredEvidenceRequired, got %v", err)
	}

	// Recovery witness: distinct premise + measured evidence -> unlocked.
	if err := task.VerifyRootPremise("premise-b", "measured", "repro confirmed"); err != nil {
		t.Fatalf("valid premise verification failed: %v", err)
	}
	if task.PremiseCheckRequired || task.ConsecutiveFailures != 0 || task.ActivePremiseID != "premise-b" {
		t.Fatalf("expected unlocked state on premise-b, got %+v", task)
	}
}
