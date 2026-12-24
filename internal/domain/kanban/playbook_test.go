package kanban_test

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestClassifyWorkType_AllSevenTypes(t *testing.T) {
	cases := []struct {
		title string
		meta  map[string]string
		want  kanban.WorkType
	}{
		{"Any title", map[string]string{"work_type": "perf"}, kanban.WorkPerf},
		{"Specify swarm lifecycle in Spock", nil, kanban.WorkFormalSpec},
		{"Expose authenticated RBAC bearer token gateway", nil, kanban.WorkSecurity},
		{"Fix memory leak in worker pool", nil, kanban.WorkBugFix},
		{"Refactor runtime router ports", nil, kanban.WorkRefactoring},
		{"Optimize latency benchmark", nil, kanban.WorkPerf},
		{"Investigate timeout spike", nil, kanban.WorkInvestigation},
		{"Add MCP front-door stage prompts", nil, kanban.WorkFeature},
	}
	for _, tc := range cases {
		got := kanban.ClassifyWorkType(kanban.Card{Title: tc.title, Metadata: tc.meta})
		if got != tc.want {
			t.Errorf("ClassifyWorkType(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestPlaybookFor_DistinctPerWorkType(t *testing.T) {
	bugSteps := kanban.PlaybookFor(kanban.WorkBugFix, kanban.StatusDoing)
	perfSteps := kanban.PlaybookFor(kanban.WorkPerf, kanban.StatusDoing)
	secSteps := kanban.PlaybookFor(kanban.WorkSecurity, kanban.StatusDoing)
	if len(bugSteps) == 0 || bugSteps[0].ID != "repro-before-fix" {
		t.Fatalf("bug-fix first step = %+v, want repro-before-fix", bugSteps)
	}
	if len(perfSteps) == 0 || perfSteps[0].ID != "baseline-measured" {
		t.Fatalf("perf first step = %+v, want baseline-measured", perfSteps)
	}
	if len(secSteps) == 0 || secSteps[0].ID != "fail-closed-negative-test" {
		t.Fatalf("security first step = %+v, want fail-closed-negative-test", secSteps)
	}
}

func TestValidateReviewReadiness_SpockTrace(t *testing.T) {
	// Trace 1: witness_clean_bugfix_to_done -> accepted.
	okDisp := []kanban.StepDisposition{
		{StepID: "repro-before-fix", Status: "done"},
		{StepID: "real-surface-proof", Status: "done", Evidence: kanban.EvidenceMeasured},
	}
	okCit := []kanban.PrincipleCitation{
		{PrincipleID: "prove-it-works", Decision: "Verified live HTTP endpoint after patch."},
	}
	if v := kanban.ValidateReviewReadiness(kanban.WorkBugFix, okDisp, okCit); len(v) != 0 {
		t.Fatalf("clean bugfix expected 0 violations, got %v", v)
	}

	// Trace 2: witness_explicit_na_skip_to_done -> accepted with explicit reason.
	skipOK := []kanban.StepDisposition{
		{StepID: "repro-before-fix", Status: "skipped", Reason: "n/a: deterministic unit test covers regression"},
		{StepID: "real-surface-proof", Status: "done", Evidence: kanban.EvidenceMeasured},
	}
	if v := kanban.ValidateReviewReadiness(kanban.WorkBugFix, skipOK, okCit); len(v) != 0 {
		t.Fatalf("explicit skip expected 0 violations, got %v", v)
	}

	// Mutation 1: bug_allow_silent_skip -> rejected.
	silentSkip := []kanban.StepDisposition{
		{StepID: "repro-before-fix", Status: "skipped", Reason: ""},
		{StepID: "real-surface-proof", Status: "done", Evidence: kanban.EvidenceMeasured},
	}
	if v := kanban.ValidateReviewReadiness(kanban.WorkBugFix, silentSkip, okCit); len(v) == 0 || !strings.Contains(strings.Join(v, ";"), "explicit reason") {
		t.Fatalf("silent skip must fail, got %v", v)
	}

	// Mutation 2: bug_guess_satisfies_proof -> rejected.
	guessProof := []kanban.StepDisposition{
		{StepID: "repro-before-fix", Status: "done"},
		{StepID: "real-surface-proof", Status: "done", Evidence: kanban.EvidenceGuess},
	}
	if v := kanban.ValidateReviewReadiness(kanban.WorkBugFix, guessProof, okCit); len(v) == 0 || !strings.Contains(strings.Join(v, ";"), "measured") {
		t.Fatalf("guess proof must fail, got %v", v)
	}

	// Hollow citation (no concrete decision) -> rejected.
	if v := kanban.ValidateReviewReadiness(kanban.WorkBugFix, okDisp, []kanban.PrincipleCitation{{PrincipleID: "prove-it-works", Decision: " "}}); len(v) == 0 {
		t.Fatal("hollow citation must fail")
	}
}
