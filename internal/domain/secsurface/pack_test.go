package secsurface

import (
	"errors"
	"strings"
	"testing"
)

func goodCheck() Check {
	return Check{ID: "c1", Class: "datastore", Severity: SeverityHigh, Rationale: "r", Fix: "f", Detector: Detector{Kind: DetectorFileRule, Params: map[string]string{"glob": "*.json", "mode": ModeForbid, "regex": "x"}}}
}

func TestCheckInvariants(t *testing.T) {
	cases := map[string]struct {
		mut  func(*Check)
		want string
	}{
		"valid":                {func(*Check) {}, ""},
		"critical attestation": {func(c *Check) { c.Severity, c.Detector.Kind = SeverityCritical, DetectorAttestation }, "machine detector"},
		"high without fix":     {func(c *Check) { c.Fix = " " }, "needs a fix hint"},
		"critical without fix": {func(c *Check) { c.Severity, c.Fix = SeverityCritical, "" }, "needs a fix hint"},
		"medium without fix":   {func(c *Check) { c.Severity, c.Fix = SeverityMedium, "" }, ""},
		"critical ontology rule": {func(c *Check) {
			c.Severity, c.Detector.Kind, c.Detector.Params = SeverityCritical, DetectorOntologyRule, nil
		}, ""},
		"no id":            {func(c *Check) { c.ID = "" }, "no id"},
		"no class":         {func(c *Check) { c.Class = "" }, "missing field class"},
		"no severity":      {func(c *Check) { c.Severity = "" }, "missing field severity"},
		"unknown severity": {func(c *Check) { c.Severity = "urgent" }, "unknown severity"},
		"no rationale":     {func(c *Check) { c.Rationale = "" }, "missing field rationale"},
		"no detector":      {func(c *Check) { c.Detector.Kind = "" }, "missing field detector.kind"},
		"unknown detector": {func(c *Check) { c.Detector.Kind = "llm_judge" }, "unknown detector kind"},
	}
	for name, tc := range cases {
		c := goodCheck()
		tc.mut(&c)
		err := c.Validate()
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: want valid, got %v", name, err)
			}
			continue
		}
		if !errors.Is(err, ErrPackInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

func TestPackInvariants(t *testing.T) {
	known := func(c string) bool { return c == "datastore" }
	good := func() Pack {
		return Pack{ID: "p", Version: "1", Layer: LayerStack, Checks: map[string]Check{"c1": goodCheck()}}
	}
	cases := map[string]struct {
		mut  func(*Pack)
		want string
	}{
		"valid":         {func(*Pack) {}, ""},
		"no id":         {func(p *Pack) { p.ID = "" }, "missing field id"},
		"no version":    {func(p *Pack) { p.Version = "" }, "missing field version"},
		"no layer":      {func(p *Pack) { p.Layer = "" }, "missing field layer"},
		"unknown layer": {func(p *Pack) { p.Layer = "edge" }, "unknown layer"},
		"no checks":     {func(p *Pack) { p.Checks = nil }, "no checks"},
		"unknown class": {func(p *Pack) { c := p.Checks["c1"]; c.Class = "widget"; p.Checks["c1"] = c }, "check c1: unknown class"},
		"bad check":     {func(p *Pack) { c := p.Checks["c1"]; c.Severity = ""; p.Checks["c1"] = c }, "pack p: "},
	}
	for name, tc := range cases {
		p := good()
		tc.mut(&p)
		err := p.Validate(known)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: want valid, got %v", name, err)
			}
			continue
		}
		if !errors.Is(err, ErrPackInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

func TestChecksOfRefusesADuplicateAcrossPacks(t *testing.T) {
	a := Pack{ID: "a", Checks: map[string]Check{"c1": goodCheck()}}
	b := Pack{ID: "b", Checks: map[string]Check{"c1": goodCheck()}}
	if _, err := ChecksOf([]Pack{a, b}); err == nil || !strings.Contains(err.Error(), "in pack a and in pack b") {
		t.Errorf("want a duplicate error with both packs, got %v", err)
	}
	got, err := ChecksOf([]Pack{a})
	if err != nil || got["c1"].Pack != "a" || got["c1"].ID != "c1" {
		t.Errorf("ChecksOf must set id and pack: %+v %v", got, err)
	}
}

func TestImplicitRules(t *testing.T) {
	checks := map[string]Check{"c1": goodCheck()}
	rules, err := WithImplicitRules(checks, nil)
	if err != nil || len(rules) != 1 || rules[0].Head.Name != "c1" || rules[0].Body[0] != (Literal{Pred: PredClass, Name: "datastore"}) {
		t.Errorf("a check with no rule gets the class rule: %+v %v", rules, err)
	}
	c := goodCheck()
	c.Detector.Kind = DetectorOntologyRule
	if _, err := WithImplicitRules(map[string]Check{"c1": c}, nil); err == nil || !strings.Contains(err.Error(), "ontology_rule but no rule") {
		t.Errorf("an ontology_rule check needs an explicit rule, got %v", err)
	}
}
