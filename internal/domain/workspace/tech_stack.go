package workspace

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrTechVocabInvalid is the cause of each technology vocabulary validation error.
var ErrTechVocabInvalid = errors.New("workspace: invalid tech vocabulary")

// Stack finding kinds (CD-WORKSPACE-STACK-VOCAB).
const (
	FindingUnknownTech         = "unknown_tech"
	FindingUnknownDeployTarget = "unknown_deploy_target"
	FindingPlatformAmbiguous   = "platform_ambiguous"
	FindingPlatformMissing     = "platform_missing"
)

// Platform sources of a stack reading.
const (
	PlatformFromDeployTarget = "deploy_target"
	PlatformFromTechs        = "techs"
	PlatformFromNone         = "none"
)

// Tech is one canonical technology of the vocabulary.
type Tech struct {
	Class    string   `yaml:"class" json:"class"`
	Layer    string   `yaml:"layer" json:"layer"`
	Platform string   `yaml:"platform" json:"platform,omitempty"`
	Aliases  []string `yaml:"aliases" json:"aliases"`
}

// TechVocab maps the free text of a declared stack to canonical technology ids.
type TechVocab struct {
	Version       int               `yaml:"version" json:"version"`
	Classes       []string          `yaml:"classes" json:"classes"`
	Layers        []string          `yaml:"layers" json:"layers"`
	Platforms     []string          `yaml:"platforms" json:"platforms"`
	Techs         map[string]Tech   `yaml:"techs" json:"techs"`
	DeployTargets map[string]string `yaml:"deploy_targets" json:"deploy_targets"`
	// Hash is the SHA-256 of the source file. The loader sets it.
	Hash string `yaml:"-" json:"hash"`

	lookup map[string]string
}

// StackFinding is one part of a declared stack that UKAR cannot read as written.
type StackFinding struct {
	Kind   string `json:"kind"`
	Value  string `json:"value,omitempty"`
	Reason string `json:"reason"`
}

// StackReading is the canonical view of a declared stack. It is computed on read and never stored.
type StackReading struct {
	Techs          []string       `json:"techs"`
	Platforms      []string       `json:"platforms"`
	PlatformSource string         `json:"platform_source"`
	Findings       []StackFinding `json:"findings,omitempty"`
	VocabHash      string         `json:"vocab_hash"`
}

// NormalizeTechToken trims, lower-cases and collapses the inner spaces of one token.
func NormalizeTechToken(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// Validate refuses a value outside a closed set and an alias that two ids share. It builds the alias lookup.
func (v *TechVocab) Validate() error {
	if v.Version < 1 {
		return fmt.Errorf("%w: version %d must be 1 or more", ErrTechVocabInvalid, v.Version)
	}
	classes, layers, platforms := setOf(v.Classes), setOf(v.Layers), setOf(v.Platforms)
	v.lookup = map[string]string{}
	claim := func(alias, id string) error {
		if alias == "" || alias != NormalizeTechToken(alias) || strings.Contains(alias, ",") {
			return fmt.Errorf("%w: tech %q has alias %q that is not normalized", ErrTechVocabInvalid, id, alias)
		}
		if other, ok := v.lookup[alias]; ok && other != id {
			return fmt.Errorf("%w: alias %q is used by %q and %q", ErrTechVocabInvalid, alias, other, id)
		}
		v.lookup[alias] = id
		return nil
	}
	for _, id := range sortedTechIDs(v.Techs) {
		t := v.Techs[id]
		switch {
		case !classes[t.Class]:
			return fmt.Errorf("%w: tech %q has unknown class %q", ErrTechVocabInvalid, id, t.Class)
		case !layers[t.Layer]:
			return fmt.Errorf("%w: tech %q has unknown layer %q", ErrTechVocabInvalid, id, t.Layer)
		case t.Platform != "" && !platforms[t.Platform]:
			return fmt.Errorf("%w: tech %q has unknown platform %q", ErrTechVocabInvalid, id, t.Platform)
		}
		for _, alias := range append([]string{strings.ReplaceAll(id, "_", " "), id}, t.Aliases...) {
			if err := claim(alias, id); err != nil {
				return err
			}
		}
	}
	for target, p := range v.DeployTargets {
		if p != "" && !platforms[p] {
			return fmt.Errorf("%w: deploy target %q maps to unknown platform %q", ErrTechVocabInvalid, target, p)
		}
	}
	return nil
}

// Read gives the canonical view of a declared stack. Validate must pass first.
// An entry can hold a comma list. A non-empty deploy target wins over the platforms of the techs.
func (v *TechVocab) Read(stack []string, target DeployTarget) StackReading {
	r := StackReading{Techs: []string{}, Platforms: []string{}, VocabHash: v.Hash}
	ids, seenUnknown := map[string]bool{}, map[string]bool{}
	for _, entry := range stack {
		for _, raw := range strings.Split(entry, ",") {
			token := NormalizeTechToken(raw)
			if token == "" {
				continue
			}
			if id, ok := v.lookup[token]; ok {
				ids[id] = true
			} else if !seenUnknown[token] {
				seenUnknown[token] = true
				r.Findings = append(r.Findings, StackFinding{Kind: FindingUnknownTech, Value: strings.TrimSpace(raw),
					Reason: "the token is not in the tech vocabulary; no pack is chosen for it"})
			}
		}
	}
	r.Techs = sortedSet(ids)
	v.readPlatform(&r, target)
	return r
}

func (v *TechVocab) readPlatform(r *StackReading, target DeployTarget) {
	if target != "" {
		p, ok := v.DeployTargets[string(target)]
		if !ok {
			r.PlatformSource = PlatformFromNone
			r.Findings = append(r.Findings, StackFinding{Kind: FindingUnknownDeployTarget, Value: string(target),
				Reason: "the deploy target is not in the vocabulary; the platform is not derived from the techs"})
			return
		}
		r.PlatformSource = PlatformFromDeployTarget
		if p != "" {
			r.Platforms = []string{p}
		}
		return
	}
	platforms := map[string]bool{}
	for _, id := range r.Techs {
		if p := v.Techs[id].Platform; p != "" {
			platforms[p] = true
		}
	}
	r.Platforms = sortedSet(platforms)
	switch len(r.Platforms) {
	case 0:
		r.PlatformSource = PlatformFromNone
		r.Findings = append(r.Findings, StackFinding{Kind: FindingPlatformMissing,
			Reason: "deploy_target is empty and no tech implies a hosting platform"})
	case 1:
		r.PlatformSource = PlatformFromTechs
	default:
		r.PlatformSource = PlatformFromTechs
		r.Findings = append(r.Findings, StackFinding{Kind: FindingPlatformAmbiguous, Value: strings.Join(r.Platforms, ","),
			Reason: "deploy_target is empty and the techs imply more than one hosting platform; each one applies"})
	}
}

func setOf(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedTechIDs(m map[string]Tech) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
