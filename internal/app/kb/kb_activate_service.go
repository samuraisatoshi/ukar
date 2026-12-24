package kbapp

import "github.com/samuraisatoshi/ukar/internal/domain/kb"

// Type aliases — canonical definitions live in internal/domain/kb (CD-939).
// Preserved here for backward compatibility with existing callers in kbhttp.
type (
	ActivateRequest  = kb.ActivateRequest
	ActivateResult   = kb.ActivateResult
	ConfidenceChange = kb.ConfidenceChange
	KBActivator      = kb.KBActivator
)
