package secsurface

import (
	"errors"
	"testing"
)

func TestFirebaseRulesParams(t *testing.T) {
	ok := []map[string]string{
		{"service": FirebaseDatabase, "rule": RuleMissingRules},
		{"service": FirebaseDatabase, "rule": RuleOpenRoot},
		{"service": FirebaseFirestore, "rule": RuleAllowIfTrue},
		{"service": FirebaseStorage, "rule": RuleTestMode},
	}
	for _, p := range ok {
		if err := validateFirebaseRules("c", p); err != nil {
			t.Errorf("%v: %v", p, err)
		}
	}
	bad := []map[string]string{
		{"service": "hosting", "rule": RuleMissingRules},
		{"service": FirebaseDatabase, "rule": RuleAllowIfTrue},
		{"service": FirebaseFirestore, "rule": RuleOpenRoot},
		{"service": FirebaseStorage},
	}
	for _, p := range bad {
		if err := validateFirebaseRules("c", p); !errors.Is(err, ErrPackInvalid) {
			t.Errorf("%v must be refused, got %v", p, err)
		}
	}
	c := Check{ID: "c", Detector: Detector{Kind: DetectorFirebaseRules, Params: map[string]string{"service": FirebaseDatabase, "rule": RuleOpenRoot, "glob": "x"}}}
	if err := validateParams(c); !errors.Is(err, ErrPackInvalid) {
		t.Errorf("an unknown param must be refused, got %v", err)
	}
}
