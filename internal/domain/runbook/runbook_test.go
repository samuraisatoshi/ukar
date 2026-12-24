package runbook

import (
	"errors"
	"testing"
)

func validStep() Step {
	return Step{Index: 0, Description: "build", Command: "go build ./...", Target: TargetLocal}
}

func TestRunbook_Validate_OK(t *testing.T) {
	rb := Runbook{ID: "rb-1", Title: "Redeploy", Steps: []Step{validStep()}}
	if err := rb.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunbook_Validate_Errors(t *testing.T) {
	cases := []struct {
		name string
		rb   Runbook
		want error
	}{
		{"no id", Runbook{Title: "t", Steps: []Step{validStep()}}, ErrInvalidRunbook},
		{"no title", Runbook{ID: "x", Steps: []Step{validStep()}}, ErrInvalidRunbook},
		{"no steps", Runbook{ID: "x", Title: "t"}, ErrInvalidRunbook},
		{"empty command", Runbook{ID: "x", Title: "t", Steps: []Step{{Target: TargetLocal}}}, ErrInvalidStep},
		{"bad target", Runbook{ID: "x", Title: "t", Steps: []Step{{Command: "c", Target: "remote"}}}, ErrInvalidStep},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.rb.Validate()
			if !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

// TestStep_Interactive_RequiresTimeout is the no-hang invariant: an interactive
// step without a positive timeout must be rejected so the engine can never block
// forever on a prompt.
func TestStep_Interactive_RequiresTimeout(t *testing.T) {
	bad := Step{Command: "gcloud auth login", Target: TargetLocal, Interactive: true}
	if err := bad.Validate(); !errors.Is(err, ErrInvalidStep) {
		t.Fatalf("interactive step without timeout should fail, got: %v", err)
	}
	good := bad
	good.TimeoutSec = 120
	if err := good.Validate(); err != nil {
		t.Errorf("interactive step with timeout should pass, got: %v", err)
	}
}

func TestStep_Prompt_Validation(t *testing.T) {
	s := Step{Command: "c", Target: TargetLocal, Interactive: true, TimeoutSec: 10,
		Prompts: []Prompt{{Match: ""}}}
	if err := s.Validate(); !errors.Is(err, ErrInvalidStep) {
		t.Errorf("empty prompt.match should fail, got: %v", err)
	}
	s.Prompts = []Prompt{{Match: "Password:"}} // neither respond nor ask_user
	if err := s.Validate(); !errors.Is(err, ErrInvalidStep) {
		t.Errorf("prompt without respond/ask_user should fail, got: %v", err)
	}
	s.Prompts = []Prompt{{Match: "Password:", AskUser: true}}
	if err := s.Validate(); err != nil {
		t.Errorf("valid ask_user prompt should pass, got: %v", err)
	}
}

func TestSameContent(t *testing.T) {
	base := Runbook{
		Title: "Deployment x", Description: "desc", Type: TypeDeployment,
		Steps: []Step{{Description: "build", Command: "go build", Target: TargetLocal, TimeoutSec: 300}},
	}
	sameButDifferentLifecycle := base
	sameButDifferentLifecycle.Version = 7
	sameButDifferentLifecycle.Active = false
	sameButDifferentLifecycle.WorkspaceID = "other-ws"
	if !SameContent(base, sameButDifferentLifecycle) {
		t.Error("SameContent should ignore Version/Active/WorkspaceID — those are lifecycle, not content")
	}

	diffTitle := base
	diffTitle.Title = "different"
	if SameContent(base, diffTitle) {
		t.Error("SameContent should detect a Title change")
	}

	diffStepCount := base
	diffStepCount.Steps = append(append([]Step{}, base.Steps...), Step{Command: "extra"})
	if SameContent(base, diffStepCount) {
		t.Error("SameContent should detect a step count change")
	}

	diffStepCommand := base
	diffStepCommand.Steps = []Step{{Description: "build", Command: "go build -v", Target: TargetLocal, TimeoutSec: 300}}
	if SameContent(base, diffStepCommand) {
		t.Error("SameContent should detect a step Command change")
	}
}
