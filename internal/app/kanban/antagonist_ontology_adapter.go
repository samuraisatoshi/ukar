package kbapp

import (
	"context"
	"strings"
)

// EnrichAntagonistRequest appends active BusinessRules, Invariants, and
// Constraints for touched symbols into base.ProblemContext without altering the
// strict three-field AntagonistRequest contract.
func EnrichAntagonistRequest(
	ctx context.Context,
	workspaceID string,
	symbols []string,
	base AntagonistRequest,
	port OntologyGatePort,
) AntagonistRequest {
	if port == nil || workspaceID == "" || len(symbols) == 0 {
		return base
	}
	extra, err := port.AntagonistContext(ctx, workspaceID, symbols)
	if err != nil {
		return base
	}
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return base
	}
	if strings.TrimSpace(base.ProblemContext) == "" {
		base.ProblemContext = extra
	} else {
		base.ProblemContext = base.ProblemContext + "\n\nActive ontology constraints:\n" + extra
	}
	return base
}
