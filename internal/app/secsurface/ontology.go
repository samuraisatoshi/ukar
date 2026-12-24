// Package secsurfaceapp loads the security surface ontology (EP-SECURITY-SURFACE-GATE).
// ontology.go — parse the rule, fact and reference files and compile them (CD-SECSURF-ONTOLOGY).
package secsurfaceapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// Sources are the raw ontology files. RefsPin is the expected SHA-256 of Refs, in hex.
type Sources struct {
	Rules, Facts, Refs []byte
	RefsPin            string
}

// rulesFile holds only rules. The checks come from the packs (CD-SECSURF-PACK-SCHEMA).
type rulesFile struct {
	Version int               `yaml:"version"`
	Rules   []secsurface.Rule `yaml:"rules"`
}

type factsFile struct {
	Version int                        `yaml:"version"`
	Facts   map[string]secsurface.Fact `yaml:"facts"`
}

// DefaultSources are the embedded files.
func DefaultSources() Sources {
	return Sources{Rules: ontology.SecSurfaceRulesYAML, Facts: ontology.SecSurfaceFactsYAML,
		Refs: ontology.SecSurfaceRefsYAML, RefsPin: ontology.SecSurfaceRefsPin}
}

// DefaultTBox parses the embedded TBox.
func DefaultTBox() (icg.TBox, error) { return icgapp.ParseTBox(ontology.TBoxYAML) }

// LoadOntology checks the reference pin, decodes each file with unknown keys refused, takes the checks from
// the packs (CD-SECSURF-PACK-SCHEMA), adds the implicit class rules and compiles the rules.
// The rule set hash covers every input that can change a tree: rules, facts, references and packs.
func LoadOntology(tbox icg.TBox, src Sources, packs secsurface.PackSet) (secsurface.RuleSet, error) {
	sum := sha256.Sum256(src.Refs)
	if got, want := hex.EncodeToString(sum[:]), strings.TrimSpace(src.RefsPin); got != want {
		return secsurface.RuleSet{}, fmt.Errorf("%w: reference file sha256 %s does not equal the pin %s", secsurface.ErrOntologyInvalid, got, want)
	}
	if packs.Hash == "" || len(packs.Packs) == 0 {
		return secsurface.RuleSet{}, fmt.Errorf("%w: no check packs are loaded", secsurface.ErrOntologyInvalid)
	}
	var refs secsurface.References
	if err := decodeStrict(src.Refs, &refs); err != nil {
		return secsurface.RuleSet{}, fmt.Errorf("%w: references: %v", secsurface.ErrOntologyInvalid, err)
	}
	var facts factsFile
	if err := decodeStrict(src.Facts, &facts); err != nil {
		return secsurface.RuleSet{}, fmt.Errorf("%w: facts: %v", secsurface.ErrOntologyInvalid, err)
	}
	var rules rulesFile
	if err := decodeStrict(src.Rules, &rules); err != nil {
		return secsurface.RuleSet{}, fmt.Errorf("%w: rules: %v", secsurface.ErrOntologyInvalid, err)
	}
	checks, err := secsurface.ChecksOf(packs.Packs)
	if err != nil {
		return secsurface.RuleSet{}, err
	}
	all, err := secsurface.WithImplicitRules(checks, rules.Rules)
	if err != nil {
		return secsurface.RuleSet{}, err
	}
	rs, err := secsurface.Compile(tbox, facts.Facts, checks, refs, all)
	if err != nil {
		return secsurface.RuleSet{}, err
	}
	h := sha256.New()
	for _, part := range [][]byte{src.Rules, src.Facts, src.Refs, []byte(packs.Hash)} {
		fmt.Fprintf(h, "%d:", len(part))
		h.Write(part)
	}
	return rs.WithHash(hex.EncodeToString(h.Sum(nil))), nil
}

func decodeStrict(raw []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(v)
}
