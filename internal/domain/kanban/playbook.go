package kanban

import (
	"fmt"
	"strings"
)

// WorkType classifies the engineering nature of a kanban card so next-step and
// review gates apply the matching SDLC playbook.
type WorkType string

const (
	WorkFeature       WorkType = "feature"
	WorkBugFix        WorkType = "bug-fix"
	WorkRefactoring   WorkType = "refactoring"
	WorkInvestigation WorkType = "investigation"
	WorkPerf          WorkType = "perf"
	WorkSecurity      WorkType = "security"
	WorkFormalSpec    WorkType = "formal-spec"
)

// EvidenceKind labels the epistemic certainty of a verification claim.
type EvidenceKind string

const (
	EvidenceMeasured EvidenceKind = "measured"
	EvidenceInferred EvidenceKind = "inferred"
	EvidenceGuess    EvidenceKind = "guess"
)

// PlaybookStep is one ordered action inside a task-typed SDLC playbook.
type PlaybookStep struct {
	ID       string `json:"id"`
	Phase    string `json:"phase"`
	Title    string `json:"title"`
	Required bool   `json:"required"`
}

// StepDisposition records whether a playbook step ran or was skipped with a reason.
type StepDisposition struct {
	StepID   string       `json:"step_id"`
	Status   string       `json:"status"` // done | skipped
	Reason   string       `json:"reason,omitempty"`
	Evidence EvidenceKind `json:"evidence,omitempty"`
}

// PrincipleCitation pairs an atomic principle ID with the concrete decision it changed.
type PrincipleCitation struct {
	PrincipleID string `json:"principle_id"`
	Decision    string `json:"decision"`
}

// Principle describes one on-demand atomic engineering principle.
type Principle struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
}

var atomicPrinciples = []Principle{
	{ID: "attack-the-premise", Summary: "After two failures sharing one assumption, stop and test a new root premise."},
	{ID: "prove-it-works", Summary: "Verify the real artifact, never a mock or proxy alone."},
	{ID: "subtract-before-add", Summary: "Remove dead complexity before adding new abstractions."},
	{ID: "boundary-discipline", Summary: "Validate inputs and scope at trust boundaries; fail closed."},
	{ID: "separate-before-serializing", Summary: "Isolate parallel workers in separate worktrees before integrating."},
	{ID: "encode-lessons-in-structure", Summary: "Promote recurring faults into types, tests, or gates instead of prose."},
	{ID: "guard-the-context-window", Summary: "Search before reading, slice narrowly, and load depth on demand."},
	{ID: "measured-evidence-only", Summary: "Only measured evidence satisfies review and premise verification gates."},
}

// AtomicPrinciples returns a copy of the canonical principle catalog.
func AtomicPrinciples() []Principle {
	out := make([]Principle, len(atomicPrinciples))
	copy(out, atomicPrinciples)
	return out
}

func isKnownPrinciple(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range atomicPrinciples {
		if p.ID == norm {
			return true
		}
	}
	return false
}

// ParseWorkType parses a raw work type string.
func ParseWorkType(raw string) (WorkType, bool) {
	switch WorkType(strings.ToLower(strings.TrimSpace(raw))) {
	case WorkFeature:
		return WorkFeature, true
	case WorkBugFix:
		return WorkBugFix, true
	case WorkRefactoring:
		return WorkRefactoring, true
	case WorkInvestigation:
		return WorkInvestigation, true
	case WorkPerf:
		return WorkPerf, true
	case WorkSecurity:
		return WorkSecurity, true
	case WorkFormalSpec:
		return WorkFormalSpec, true
	default:
		return "", false
	}
}

// ClassifyWorkType determines a card's work type from explicit metadata or
// deterministic keyword rules on title and description.
func ClassifyWorkType(c Card) WorkType {
	if c.Metadata != nil {
		if wt, ok := ParseWorkType(c.Metadata["work_type"]); ok {
			return wt
		}
	}
	text := strings.ToLower(c.Title + " " + c.Description)
	switch {
	case containsAny(text, "formal spec", "tla+", "tlc-rs", "spock", "lean4", "lean 4", "invariant proof"):
		return WorkFormalSpec
	case containsAny(text, "rbac", "auth", "security", "bearer token", "cve", "waf", "dast", "tenant isolation", "fail-closed"):
		return WorkSecurity
	case containsAny(text, "fix ", "bug", "regression", "leak", "crash", "broken"):
		return WorkBugFix
	case containsAny(text, "refactor", "decompose", "simplify", "generalize", "split ", "cleanup"):
		return WorkRefactoring
	case containsAny(text, "perf", "latency", "throughput", "benchmark", "memory", "optimize"):
		return WorkPerf
	case containsAny(text, "investigate", "investigation", "diagnose", "forensics", "audit", "evaluate"):
		return WorkInvestigation
	default:
		return WorkFeature
	}
}

func containsAny(s string, terms ...string) bool {
	for _, t := range terms {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

// PlaybookFor returns the ordered checklist matching work type and card phase.
func PlaybookFor(wt WorkType, phase CardStatus) []PlaybookStep {
	if phase == StatusBacklog || phase == StatusGrooming || phase == StatusReady {
		return []PlaybookStep{
			{ID: "scope-and-ontology", Phase: string(phase), Title: "Link v2 scope doc and ontology invariants.", Required: true},
			{ID: "grooming-validate", Phase: string(phase), Title: "Run kanban_grooming-validate and decompose cardtasks.", Required: true},
		}
	}
	if phase == StatusReview || phase == StatusTested {
		return []PlaybookStep{
			{ID: "skip-reasons-complete", Phase: string(phase), Title: "Confirm skipped steps carry explicit reasons.", Required: true},
			{ID: "antagonist-cleared", Phase: string(phase), Title: "Verify cross-vendor antagonist clearance at current artifact hash.", Required: true},
			{ID: "real-surface-proof", Phase: string(phase), Title: "Confirm measured real-surface verification passes.", Required: true},
		}
	}
	if phase != StatusDoing {
		return nil
	}
	var specific PlaybookStep
	switch wt {
	case WorkBugFix:
		specific = PlaybookStep{ID: "repro-before-fix", Phase: "doing", Title: "Reproduce failure with a failing test or trace before patching.", Required: true}
	case WorkPerf:
		specific = PlaybookStep{ID: "baseline-measured", Phase: "doing", Title: "Measure baseline latency, memory, or throughput before changing code.", Required: true}
	case WorkRefactoring:
		specific = PlaybookStep{ID: "characterization-and-subtract", Phase: "doing", Title: "Verify tests pass first and remove dead complexity before adding abstractions.", Required: true}
	case WorkSecurity:
		specific = PlaybookStep{ID: "fail-closed-negative-test", Phase: "doing", Title: "Add negative tests proving unsafe inputs fail closed.", Required: true}
	case WorkFormalSpec:
		specific = PlaybookStep{ID: "negative-mutations", Phase: "doing", Title: "Prove every safety invariant fails on a broken mutation and passes Z3 induction.", Required: true}
	case WorkInvestigation:
		specific = PlaybookStep{ID: "measured-root-cause", Phase: "doing", Title: "Anchor root cause in measured logs, traces, or code lines.", Required: true}
	default:
		specific = PlaybookStep{ID: "vertical-slice", Phase: "doing", Title: "Implement minimal hexagonal slice with targeted tests.", Required: true}
	}
	return []PlaybookStep{
		specific,
		{ID: "real-surface-proof", Phase: "doing", Title: "Verify the real artifact with measured evidence.", Required: true},
		{ID: "principle-citation", Phase: "doing", Title: "Cite applied principles alongside the decisions they changed.", Required: true},
	}
}

// PrinciplesFor returns relevant principle IDs for a work type and phase.
func PrinciplesFor(wt WorkType, phase CardStatus) []string {
	if phase == StatusReview || phase == StatusTested {
		return []string{"prove-it-works", "measured-evidence-only", "attack-the-premise"}
	}
	switch wt {
	case WorkBugFix:
		return []string{"attack-the-premise", "prove-it-works", "measured-evidence-only"}
	case WorkRefactoring:
		return []string{"subtract-before-add", "boundary-discipline", "prove-it-works"}
	case WorkSecurity:
		return []string{"boundary-discipline", "encode-lessons-in-structure", "measured-evidence-only"}
	case WorkFormalSpec:
		return []string{"encode-lessons-in-structure", "measured-evidence-only", "boundary-discipline"}
	case WorkPerf:
		return []string{"measured-evidence-only", "prove-it-works", "subtract-before-add"}
	default:
		return []string{"guard-the-context-window", "prove-it-works", "separate-before-serializing"}
	}
}

// ValidateReviewReadiness enforces INV-PLAYBOOK-NO-SILENT-SKIP and
// INV-MEASURED-PROOF-ONLY before a card moves from doing to review.
func ValidateReviewReadiness(wt WorkType, dispositions []StepDisposition, citations []PrincipleCitation) []string {
	byID := make(map[string]StepDisposition, len(dispositions))
	for _, d := range dispositions {
		byID[strings.TrimSpace(d.StepID)] = d
	}
	var violations []string
	for _, step := range PlaybookFor(wt, StatusDoing) {
		if !step.Required || step.ID == "principle-citation" {
			continue
		}
		d, ok := byID[step.ID]
		if !ok {
			violations = append(violations, fmt.Sprintf("playbook step %q has no disposition", step.ID))
			continue
		}
		switch strings.ToLower(strings.TrimSpace(d.Status)) {
		case "done":
			if step.ID == "real-surface-proof" && d.Evidence != EvidenceMeasured {
				violations = append(violations, fmt.Sprintf("playbook step %q requires measured evidence, got %q", step.ID, d.Evidence))
			}
		case "skipped":
			if strings.TrimSpace(d.Reason) == "" {
				violations = append(violations, fmt.Sprintf("skipped playbook step %q requires an explicit reason", step.ID))
			}
		default:
			violations = append(violations, fmt.Sprintf("playbook step %q has invalid status %q", step.ID, d.Status))
		}
	}
	validCitations := 0
	for _, cit := range citations {
		if isKnownPrinciple(cit.PrincipleID) && strings.TrimSpace(cit.Decision) != "" {
			validCitations++
		}
	}
	if validCitations == 0 {
		violations = append(violations, "review requires at least one known principle citation with a concrete decision")
	}
	return violations
}
