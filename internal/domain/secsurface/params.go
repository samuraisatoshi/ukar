package secsurface

// params.go — the params of each detector kind, checked when a pack loads (CD-SECSURF-EVALUATOR).
// file_rule: glob, mode (forbid|require), and regex or json_key (a dotted key path) with an optional json_equals.
// snyk: fail_on (a severity). icg_policy: the check field icg_policy. firebase_rules: service, rule. attack_path: graph, max_depth. Others: none.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// File rule modes.
const (
	ModeForbid  = "forbid"
	ModeRequire = "require"
)

var allowedParams = map[DetectorKind]map[string]bool{
	DetectorFileRule:      {"glob": true, "mode": true, "regex": true, "json_key": true, "json_equals": true},
	DetectorSnyk:          {"fail_on": true},
	DetectorICGPolicy:     {},
	DetectorAttestation:   {},
	DetectorOntologyRule:  {},
	DetectorFirebaseRules: {"service": true, "rule": true},
	DetectorAttackPath:    {"graph": true, "max_depth": true},
	DetectorLeakGuard:     {"category": true},
}

func validateParams(c Check) error {
	p := c.Detector.Params
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowedParams[c.Detector.Kind][k] {
			return fmt.Errorf("%w: check %s: detector %s takes no param %q", ErrPackInvalid, c.ID, c.Detector.Kind, k)
		}
	}
	if c.ICGPolicy != "" && c.Detector.Kind != DetectorICGPolicy {
		return fmt.Errorf("%w: check %s: icg_policy is set but the detector is %s", ErrPackInvalid, c.ID, c.Detector.Kind)
	}
	switch c.Detector.Kind {
	case DetectorFileRule:
		return validateFileRule(c.ID, p)
	case DetectorSnyk:
		if !knownSeverities[Severity(p["fail_on"])] {
			return fmt.Errorf("%w: check %s: snyk needs fail_on, one of critical, high, medium, low", ErrPackInvalid, c.ID)
		}
	case DetectorFirebaseRules:
		return validateFirebaseRules(c.ID, p)
	case DetectorAttackPath:
		return validateAttackPath(c.ID, p)
	case DetectorLeakGuard:
		return validateLeakGuard(c.ID, p)
	case DetectorICGPolicy:
		if strings.TrimSpace(c.ICGPolicy) == "" {
			return fmt.Errorf("%w: check %s: icg_policy detector needs the field icg_policy", ErrPackInvalid, c.ID)
		}
	}
	return nil
}

func validateFileRule(id string, p map[string]string) error {
	if p["glob"] == "" {
		return fmt.Errorf("%w: check %s: file_rule needs glob", ErrPackInvalid, id)
	}
	if err := ValidGlob(p["glob"]); err != nil {
		return fmt.Errorf("%w: check %s: %v", ErrPackInvalid, id, err)
	}
	if p["mode"] != ModeForbid && p["mode"] != ModeRequire {
		return fmt.Errorf("%w: check %s: file_rule needs mode forbid or require", ErrPackInvalid, id)
	}
	hasRegex, hasKey := p["regex"] != "", p["json_key"] != ""
	if hasRegex == hasKey {
		return fmt.Errorf("%w: check %s: file_rule needs exactly one of regex and json_key", ErrPackInvalid, id)
	}
	if _, ok := p["json_equals"]; ok && !hasKey {
		return fmt.Errorf("%w: check %s: json_equals needs json_key", ErrPackInvalid, id)
	}
	if hasRegex {
		if _, err := regexp.Compile(p["regex"]); err != nil {
			return fmt.Errorf("%w: check %s: regex: %v", ErrPackInvalid, id, err)
		}
	}
	if hasKey {
		for _, part := range strings.Split(p["json_key"], ".") {
			if part == "" {
				return fmt.Errorf("%w: check %s: json_key %q has an empty part", ErrPackInvalid, id, p["json_key"])
			}
		}
	}
	return nil
}

// Leak guard categories.
const (
	LeakCategorySecrets    = "secrets"
	LeakCategoryTailscale  = "tailscale"
	LeakCategoryLocalPaths = "local_paths"
)

func validateLeakGuard(id string, p map[string]string) error {
	switch p["category"] {
	case LeakCategorySecrets, LeakCategoryTailscale, LeakCategoryLocalPaths:
		return nil
	default:
		return fmt.Errorf("%w: check %s: leak_guard needs category secrets, tailscale, or local_paths", ErrPackInvalid, id)
	}
}
