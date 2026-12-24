package formalspec

import (
	"fmt"
	"strings"
)

// Analyze inspects a FormalSpec for structural completeness.
// A spec is complete when it has a non-empty title, at least one constraint,
// and at least one property. Pure domain logic — zero infra calls.
func Analyze(fs FormalSpec) AnalyzeResult {
	var missing []string
	if strings.TrimSpace(fs.Title) == "" {
		missing = append(missing, "title")
	}
	if len(fs.Constraints) == 0 {
		missing = append(missing, "constraints")
	}
	if len(fs.Properties) == 0 {
		missing = append(missing, "properties")
	}

	var suggestions []string
	if fs.Status == "" {
		suggestions = append(suggestions, fmt.Sprintf("set status to %q before validation", StatusDraft))
	}

	return AnalyzeResult{
		ID:          fs.ID,
		Title:       fs.Title,
		Complete:    len(missing) == 0,
		Missing:     missing,
		Suggestions: suggestions,
	}
}

// Validate checks that every constraint references at least one defined property.
// A constraint "references" a property when either string contains the other
// (case-insensitive substring match — a simple structural heuristic).
func Validate(fs FormalSpec) ValidateResult {
	if len(fs.Properties) == 0 {
		return ValidateResult{
			ID:     fs.ID,
			Valid:  false,
			Errors: []string{"no properties defined — cannot validate constraints"},
		}
	}

	var errs []string
	for _, c := range fs.Constraints {
		if !referencesAnyProperty(c, fs.Properties) {
			errs = append(errs, fmt.Sprintf("constraint %q does not reference any defined property", c))
		}
	}

	return ValidateResult{
		ID:     fs.ID,
		Valid:  len(errs) == 0,
		Errors: errs,
	}
}

// Report produces a structured, human-readable summary of the FormalSpec.
func Report(fs FormalSpec) ReportResult {
	status := fs.Status
	if status == "" {
		status = StatusDraft
	}

	constraints := fs.Constraints
	if constraints == nil {
		constraints = []string{}
	}
	properties := fs.Properties
	if properties == nil {
		properties = []string{}
	}

	summary := fmt.Sprintf(
		"FormalSpec %q: %d constraint(s), %d property(ies), status=%s",
		fs.Title, len(constraints), len(properties), status,
	)

	return ReportResult{
		ID:          fs.ID,
		Title:       fs.Title,
		Status:      status,
		Summary:     summary,
		Constraints: constraints,
		Properties:  properties,
	}
}

// referencesAnyProperty returns true when constraint c contains or is
// contained by at least one property (case-insensitive).
func referencesAnyProperty(c string, properties []string) bool {
	cl := strings.ToLower(c)
	for _, p := range properties {
		pl := strings.ToLower(p)
		if strings.Contains(cl, pl) || strings.Contains(pl, cl) {
			return true
		}
	}
	return false
}
