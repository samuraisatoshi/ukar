package main

import "github.com/samuraisatoshi/ukar/internal/domain/runbook"

// maskSecrets delegates to the shared domain masker (org policy: never persist
// credentials/PII in plaintext).
func maskSecrets(s string) string { return runbook.MaskSecrets(s) }

// maskRunRecord returns a copy of rec with secrets masked in every step detail,
// so the persisted audit trail never leaks credentials or PII.
func maskRunRecord(rec runbook.RunRecord) runbook.RunRecord {
	masked := make([]runbook.StepResult, len(rec.Steps))
	for i, s := range rec.Steps {
		s.Detail = maskSecrets(s.Detail)
		masked[i] = s
	}
	rec.Steps = masked
	return rec
}
