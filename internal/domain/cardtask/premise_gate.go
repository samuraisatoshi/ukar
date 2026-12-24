package cardtask

import (
	"errors"
	"fmt"
	"strings"
)

// PremiseGateThreshold is the number of consecutive validation failures that
// locks retries until a new root premise is verified with measured evidence.
const PremiseGateThreshold = 2

var (
	// ErrPremiseCheckRequired blocks a retry after PremiseGateThreshold consecutive failures.
	ErrPremiseCheckRequired = errors.New("cardtask: premise verification required before retrying")

	// ErrPremiseRecycled rejects reusing the exact premise ID that already failed.
	ErrPremiseRecycled = errors.New("cardtask: new premise_id must differ from failed premise_id")

	// ErrMeasuredEvidenceRequired rejects non-measured evidence on premise verification.
	ErrMeasuredEvidenceRequired = errors.New("cardtask: premise verification requires measured evidence")
)

// RecordValidationFailure increments the consecutive failure counter and locks
// retries once PremiseGateThreshold is reached.
func (t *CardTask) RecordValidationFailure(premiseID string) {
	t.ConsecutiveFailures++
	if trimmed := strings.TrimSpace(premiseID); trimmed != "" {
		t.ActivePremiseID = trimmed
	}
	if t.ConsecutiveFailures >= PremiseGateThreshold {
		t.PremiseCheckRequired = true
		if t.ActivePremiseID != "" {
			t.FailedPremiseID = t.ActivePremiseID
		} else {
			t.FailedPremiseID = "default"
		}
	}
}

// ResetValidationFailures clears failure counters after an approved validation.
func (t *CardTask) ResetValidationFailures() {
	t.ConsecutiveFailures = 0
	t.PremiseCheckRequired = false
}

// CheckRetryAllowed enforces INV-ATTACK-PREMISE-THRESHOLD.
func (t *CardTask) CheckRetryAllowed() error {
	if t.PremiseCheckRequired {
		return fmt.Errorf("%w (task=%s failures=%d failed_premise=%q)", ErrPremiseCheckRequired, t.ID, t.ConsecutiveFailures, t.FailedPremiseID)
	}
	return nil
}

// VerifyRootPremise unlocks a locked task only when a distinct premise ID is
// supported by measured evidence.
func (t *CardTask) VerifyRootPremise(newPremiseID, evidenceKind, _ string) error {
	if !t.PremiseCheckRequired {
		return nil
	}
	pid := strings.TrimSpace(newPremiseID)
	if pid == "" {
		return fmt.Errorf("%w: premise_verified_id is required", ErrPremiseCheckRequired)
	}
	if pid == t.FailedPremiseID {
		return fmt.Errorf("%w: %q already failed", ErrPremiseRecycled, pid)
	}
	if strings.ToLower(strings.TrimSpace(evidenceKind)) != "measured" {
		return fmt.Errorf("%w: got %q", ErrMeasuredEvidenceRequired, evidenceKind)
	}
	t.ActivePremiseID = pid
	t.ConsecutiveFailures = 0
	t.PremiseCheckRequired = false
	return nil
}
