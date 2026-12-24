package kbapp

import "github.com/samuraisatoshi/ukar/internal/domain/kb"

// Type aliases — canonical definitions live in internal/domain/kb (CD-939).
// Preserved here for backward compatibility with existing callers in kbhttp.
type (
	KBRef              = kb.KBRef
	ConfidenceTiers    = kb.ConfidenceTiers
	SprintKBSummary    = kb.SprintKBSummary
	KBSprintAggregator = kb.KBSprintAggregator
)
