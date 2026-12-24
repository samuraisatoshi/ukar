package secsurface

// pack.go — check packs: the one data format of a security check (CD-SECSURF-PACK-SCHEMA).
// Rules: obsidian-vault/12-Scope-Docs/CD-SECSURF-PACK-SCHEMA.md.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrPackInvalid wraps each reason why a check pack is refused.
var ErrPackInvalid = errors.New("secsurface: pack invalid")

// Severity of a check.
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
)

// DetectorKind is how a check gets its verdict. ontology_rule: the rule body is the violation.
type DetectorKind string

const (
	DetectorFileRule      DetectorKind = "file_rule"
	DetectorICGPolicy     DetectorKind = "icg_policy"
	DetectorSnyk          DetectorKind = "snyk"
	DetectorAttestation   DetectorKind = "attestation"
	DetectorOntologyRule  DetectorKind = "ontology_rule"
	DetectorFirebaseRules DetectorKind = "firebase_rules"
	DetectorAttackPath    DetectorKind = "attack_path"
	DetectorLeakGuard     DetectorKind = "leak_guard"
)

// Layer of a pack.
type Layer string

const (
	LayerGenome   Layer = "genome"
	LayerPlatform Layer = "platform"
	LayerStack    Layer = "stack"
)

// Verdict of one check on one commit.
type Verdict string

const (
	VerdictPass          Verdict = "pass"
	VerdictFail          Verdict = "fail"
	VerdictNeedsEvidence Verdict = "needs_evidence"
	VerdictWaived        Verdict = "waived"
	VerdictBaseline      Verdict = "baseline"
)

var (
	knownSeverities = map[Severity]bool{SeverityCritical: true, SeverityHigh: true, SeverityMedium: true, SeverityLow: true}
	knownDetectors  = map[DetectorKind]bool{DetectorFileRule: true, DetectorICGPolicy: true, DetectorSnyk: true, DetectorAttestation: true, DetectorOntologyRule: true, DetectorFirebaseRules: true, DetectorAttackPath: true, DetectorLeakGuard: true}
	knownLayers     = map[Layer]bool{LayerGenome: true, LayerPlatform: true, LayerStack: true}
)

// Detector names the detector kind. CD-SECSURF-EVALUATOR owns the params of each kind.
type Detector struct {
	Kind   DetectorKind      `yaml:"kind" json:"kind"`
	Params map[string]string `yaml:"params,omitempty" json:"params,omitempty"`
}

// Check is one security check. A pack file holds checks as a map keyed by id, so the loader sets ID and Pack.
type Check struct {
	ID        string   `yaml:"-" json:"id"`
	Pack      string   `yaml:"-" json:"pack,omitempty"`
	Class     string   `yaml:"class" json:"class"` // the TBox class the check attaches to
	Severity  Severity `yaml:"severity" json:"severity"`
	Rationale string   `yaml:"rationale" json:"rationale"`
	Detector  Detector `yaml:"detector" json:"detector"`
	ICGPolicy string   `yaml:"icg_policy,omitempty" json:"icg_policy,omitempty"`
	Refs      []string `yaml:"refs,omitempty" json:"refs,omitempty"`
	Fix       string   `yaml:"fix,omitempty" json:"fix,omitempty"` // the fix hint of a fail; required for critical and high
}

// Activation says when the stack resolver turns a pack on (CD-SECSURF-STACK-RESOLVER).
// Names are tech vocabulary ids, platform ids and ICG type ids. The genome layer is always on.
type Activation struct {
	Always    bool     `yaml:"always,omitempty" json:"always,omitempty"`
	Techs     []string `yaml:"techs,omitempty" json:"techs,omitempty"`
	Platforms []string `yaml:"platforms,omitempty" json:"platforms,omitempty"`
	ICGTypes  []string `yaml:"icg_types,omitempty" json:"icg_types,omitempty"`
}

func (a Activation) empty() bool {
	return !a.Always && len(a.Techs) == 0 && len(a.Platforms) == 0 && len(a.ICGTypes) == 0
}

// Pack is a versioned set of checks for one layer. File is the source file; the loader sets it.
type Pack struct {
	ID         string `yaml:"id" json:"id"`
	Version    string `yaml:"version" json:"version"`
	Layer      Layer  `yaml:"layer" json:"layer"`
	Activation `yaml:",inline"`
	Checks     map[string]Check `yaml:"checks" json:"checks"`
	File       string           `yaml:"-" json:"-"`
}

// PackSet is the loaded packs and the SHA-256 of their files (sorted names and bytes).
type PackSet struct {
	Packs []Pack
	Hash  string
}

// Validate checks the fields of one check. A critical check needs a machine detector, never attestation.
func (c Check) Validate() error {
	switch {
	case c.ID == "":
		return fmt.Errorf("%w: a check has no id", ErrPackInvalid)
	case c.Class == "":
		return fmt.Errorf("%w: check %s: missing field class", ErrPackInvalid, c.ID)
	case c.Severity == "":
		return fmt.Errorf("%w: check %s: missing field severity", ErrPackInvalid, c.ID)
	case !knownSeverities[c.Severity]:
		return fmt.Errorf("%w: check %s: unknown severity %q", ErrPackInvalid, c.ID, c.Severity)
	case c.Rationale == "":
		return fmt.Errorf("%w: check %s: missing field rationale", ErrPackInvalid, c.ID)
	case c.Detector.Kind == "":
		return fmt.Errorf("%w: check %s: missing field detector.kind", ErrPackInvalid, c.ID)
	case !knownDetectors[c.Detector.Kind]:
		return fmt.Errorf("%w: check %s: unknown detector kind %q", ErrPackInvalid, c.ID, c.Detector.Kind)
	case (c.Severity == SeverityCritical || c.Severity == SeverityHigh) && strings.TrimSpace(c.Fix) == "":
		return fmt.Errorf("%w: check %s: a %s check needs a fix hint", ErrPackInvalid, c.ID, c.Severity)
	case c.Severity == SeverityCritical && c.Detector.Kind == DetectorAttestation:
		return fmt.Errorf("%w: check %s: a critical check needs a machine detector, not attestation", ErrPackInvalid, c.ID)
	}
	return validateParams(c) // detector params (CD-SECSURF-EVALUATOR): params.go
}

// Validate checks the pack fields, each check, and that each check class is a known TBox class.
func (p Pack) Validate(knownClass func(string) bool) error {
	switch {
	case p.ID == "":
		return fmt.Errorf("%w: pack: missing field id", ErrPackInvalid)
	case p.Version == "":
		return fmt.Errorf("%w: pack %s: missing field version", ErrPackInvalid, p.ID)
	case p.Layer == "":
		return fmt.Errorf("%w: pack %s: missing field layer", ErrPackInvalid, p.ID)
	case !knownLayers[p.Layer]:
		return fmt.Errorf("%w: pack %s: unknown layer %q", ErrPackInvalid, p.ID, p.Layer)
	case len(p.Checks) == 0:
		return fmt.Errorf("%w: pack %s: no checks", ErrPackInvalid, p.ID)
	}
	for _, id := range sortedKeys(p.Checks) {
		c := p.Checks[id]
		c.ID = id
		if err := c.Validate(); err != nil {
			return fmt.Errorf("pack %s: %w", p.ID, err)
		}
		if !knownClass(c.Class) {
			return fmt.Errorf("%w: pack %s: check %s: unknown class %q", ErrPackInvalid, p.ID, id, c.Class)
		}
	}
	return nil
}

// ChecksOf merges the checks of the packs. A check id in two packs is refused, with both pack ids.
func ChecksOf(packs []Pack) (map[string]Check, error) {
	out := map[string]Check{}
	for _, p := range packs {
		for _, id := range sortedKeys(p.Checks) {
			if prev, dup := out[id]; dup {
				return nil, fmt.Errorf("%w: check %s is in pack %s and in pack %s", ErrPackInvalid, id, prev.Pack, p.ID)
			}
			c := p.Checks[id]
			c.ID, c.Pack = id, p.ID
			out[id] = c
		}
	}
	return out, nil
}

// WithImplicitRules adds the rule "check <- class:<Class>" for each check that no rule produces.
// An ontology_rule check needs an explicit rule: its body is the violation.
func WithImplicitRules(checks map[string]Check, rules []Rule) ([]Rule, error) {
	heads := map[string]bool{}
	for _, r := range rules {
		if r.Head != nil && r.Head.Pred == PredCheck {
			heads[r.Head.Name] = true
		}
	}
	out := append([]Rule{}, rules...)
	ids := make([]string, 0, len(checks))
	for id := range checks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if heads[id] {
			continue
		}
		if checks[id].Detector.Kind == DetectorOntologyRule {
			return nil, fmt.Errorf("%w: check %s has detector ontology_rule but no rule", ErrPackInvalid, id)
		}
		out = append(out, Rule{ID: "implicit:" + id, Head: &Head{Pred: PredCheck, Name: id},
			Body: []Literal{{Pred: PredClass, Name: checks[id].Class}}})
	}
	return out, nil
}
