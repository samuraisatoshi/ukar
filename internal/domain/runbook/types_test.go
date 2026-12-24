package runbook

import (
	"errors"
	"testing"
)

func validRB() Runbook {
	return Runbook{
		ID: "rb", WorkspaceID: "WS", Title: "T",
		Steps: []Step{{Command: "echo hi", Target: TargetLocal}},
	}
}

func TestCanonicalTypes(t *testing.T) {
	types := CanonicalTypes()
	if len(types) == 0 {
		t.Fatal("expected at least one canonical type")
	}
	if !IsCanonicalType(TypeWorkspaceReusable) {
		t.Errorf("workspace-reusable must be canonical")
	}
	if !IsCanonicalType(TypeInfraProvision) {
		t.Errorf("infra-provision must be canonical")
	}
	if IsCanonicalType("nope") {
		t.Errorf("unknown type must not be canonical")
	}
	types[0].Name = "mutated"
	if CanonicalTypes()[0].Name == "mutated" {
		t.Errorf("CanonicalTypes must return a defensive copy")
	}
}

func TestValidate_Type(t *testing.T) {
	rb := validRB()
	rb.Type = TypeWorkspaceReusable
	if err := rb.Validate(); err != nil {
		t.Errorf("canonical type must validate: %v", err)
	}
	rb.Type = "bogus"
	if err := rb.Validate(); !errors.Is(err, ErrUnknownRunbookType) {
		t.Errorf("err = %v, want ErrUnknownRunbookType", err)
	}
	rb.Type = "" // empty stays valid (backward compat)
	if err := rb.Validate(); err != nil {
		t.Errorf("empty type must validate: %v", err)
	}
}

func TestValidate_Chain(t *testing.T) {
	cases := []struct {
		name  string
		chain []ChainLink
		ok    bool
	}{
		{"valid", []ChainLink{{RunbookID: "next", When: OnSuccess}}, true},
		{"always", []ChainLink{{RunbookID: "next", When: Always}}, true},
		{"empty-id", []ChainLink{{RunbookID: "", When: OnSuccess}}, false},
		{"bad-when", []ChainLink{{RunbookID: "next", When: "maybe"}}, false},
		{"self-ref", []ChainLink{{RunbookID: "rb", When: OnFailure}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rb := validRB()
			rb.Chain = c.chain
			err := rb.Validate()
			if c.ok && err != nil {
				t.Errorf("expected valid, got %v", err)
			}
			if !c.ok && !errors.Is(err, ErrInvalidChain) {
				t.Errorf("expected ErrInvalidChain, got %v", err)
			}
		})
	}
}

func TestChainCondition_Matches(t *testing.T) {
	if !OnSuccess.Matches(RunSucceeded) || OnSuccess.Matches(RunFailed) {
		t.Errorf("on_success matching wrong")
	}
	if !OnFailure.Matches(RunFailed) || !OnFailure.Matches(RunAborted) || OnFailure.Matches(RunSucceeded) {
		t.Errorf("on_failure matching wrong")
	}
	if !Always.Matches(RunSucceeded) || !Always.Matches(RunFailed) {
		t.Errorf("always must match any outcome")
	}
}

