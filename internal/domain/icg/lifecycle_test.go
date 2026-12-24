package icg

import "testing"

func TestNextInfraStep_Ladder(t *testing.T) {
	cases := []struct {
		name      string
		state     InfraState
		wantStep  string
		wantBlock bool
		wantDone  bool
	}{
		{
			name:     "empty graph greenfield -> declare",
			state:    InfraState{Env: "prod", EntityCount: 0},
			wantStep: "declare",
		},
		{
			name:     "empty graph onboard -> route/discover",
			state:    InfraState{Env: "prod", Intent: "onboard", EntityCount: 0},
			wantStep: "route",
		},
		{
			name:     "entities without edges -> dependencies",
			state:    InfraState{Env: "prod", EntityCount: 3, EdgeCount: 0, GateOpen: true},
			wantStep: "dependencies",
		},
		{
			name:     "single entity no edges skips dependencies -> cross-check",
			state:    InfraState{Env: "prod", EntityCount: 1, EdgeCount: 0, GateOpen: true},
			wantStep: "cross-check",
		},
		{
			name:      "gate closed -> resolve-status blocked",
			state:     InfraState{Env: "prod", EntityCount: 2, EdgeCount: 1, GateOpen: false, GateReason: "2 violations"},
			wantStep:  "resolve-status",
			wantBlock: true,
		},
		{
			name:     "gate open drift not assessed -> cross-check",
			state:    InfraState{Env: "prod", EntityCount: 2, EdgeCount: 1, GateOpen: true, DriftAssessed: false},
			wantStep: "cross-check",
		},
		{
			name:     "drift missing_in_gcp -> apply",
			state:    InfraState{Env: "prod", EntityCount: 2, EdgeCount: 1, GateOpen: true, DriftAssessed: true, MissingInGCP: 2},
			wantStep: "apply",
		},
		{
			name:     "drift undeclared -> onboard-undeclared",
			state:    InfraState{Env: "prod", EntityCount: 2, EdgeCount: 1, GateOpen: true, DriftAssessed: true, MissingInGCP: 0, UndeclaredInGraph: 1},
			wantStep: "onboard-undeclared",
		},
		{
			name:     "drift clean -> done",
			state:    InfraState{Env: "prod", EntityCount: 2, EdgeCount: 1, GateOpen: true, DriftAssessed: true, MissingInGCP: 0, UndeclaredInGraph: 0},
			wantStep: "done",
			wantDone: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NextInfraStep(tc.state)
			if got.Step != tc.wantStep {
				t.Errorf("step = %q, want %q", got.Step, tc.wantStep)
			}
			if got.Blocked != tc.wantBlock {
				t.Errorf("blocked = %v, want %v", got.Blocked, tc.wantBlock)
			}
			if got.Done != tc.wantDone {
				t.Errorf("done = %v, want %v", got.Done, tc.wantDone)
			}
			if got.GuideRef == "" {
				t.Error("guide_ref must always be set")
			}
			if got.Step != "done" && got.Tool == "" {
				t.Errorf("non-terminal step %q must recommend a tool", got.Step)
			}
		})
	}
}

func TestNextInfraStep_ResolveCarriesBlocker(t *testing.T) {
	got := NextInfraStep(InfraState{Env: "prod", EntityCount: 1, GateOpen: false, GateReason: "drift: 3 missing"})
	if !got.Blocked || len(got.Blockers) == 0 || got.Blockers[0] != "drift: 3 missing" {
		t.Errorf("resolve-status must surface the gate reason as blocker: %+v", got)
	}
}
