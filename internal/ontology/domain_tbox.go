package ontology

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	domainonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"gopkg.in/yaml.v3"
)

type rawDomainTBox struct {
	Version   int `yaml:"version"`
	Classes   map[string]struct {
		Parent   string `yaml:"parent"`
		Abstract bool   `yaml:"abstract"`
	} `yaml:"classes"`
	Relations map[string]struct {
		Domain []string `yaml:"domain"`
		Range  []string `yaml:"range"`
	} `yaml:"relations"`
}

// LoadDomainTBox parses and validates the embedded domain-tbox.yaml file.
func LoadDomainTBox() (domainonto.TBox, error) {
	return ParseDomainTBox(DomainTBoxYAML)
}

// ParseDomainTBox parses raw YAML bytes into a validated domainonto.TBox.
func ParseDomainTBox(data []byte) (domainonto.TBox, error) {
	var raw rawDomainTBox
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return domainonto.TBox{}, fmt.Errorf("ontology: parse domain-tbox.yaml: %w", err)
	}
	if raw.Version <= 0 {
		return domainonto.TBox{}, fmt.Errorf("ontology: domain-tbox version must be > 0")
	}

	sum := sha256.Sum256(data)
	tb := domainonto.TBox{
		Version:   raw.Version,
		Hash:      hex.EncodeToString(sum[:]),
		Classes:   make(map[string]domainonto.ClassSpec, len(raw.Classes)),
		Relations: make(map[domainonto.RelationKind]domainonto.RelationSpec, len(raw.Relations)),
	}
	for id, c := range raw.Classes {
		tb.Classes[id] = domainonto.ClassSpec{Parent: c.Parent, Abstract: c.Abstract}
	}
	for id, c := range tb.Classes {
		if c.Parent != "" {
			if _, ok := tb.Classes[c.Parent]; !ok {
				return domainonto.TBox{}, fmt.Errorf("ontology: class %q references unknown parent %q", id, c.Parent)
			}
		}
	}

	for rName, r := range raw.Relations {
		rk := domainonto.RelationKind(rName)
		if !rk.Valid() {
			return domainonto.TBox{}, fmt.Errorf("ontology: unknown relation %q in domain-tbox.yaml", rName)
		}
		if len(r.Domain) == 0 || len(r.Range) == 0 {
			return domainonto.TBox{}, fmt.Errorf("ontology: relation %q must declare domain and range", rName)
		}
		for _, d := range r.Domain {
			if _, ok := tb.Classes[d]; !ok {
				return domainonto.TBox{}, fmt.Errorf("ontology: relation %q domain references unknown class %q", rName, d)
			}
		}
		for _, rg := range r.Range {
			if _, ok := tb.Classes[rg]; !ok {
				return domainonto.TBox{}, fmt.Errorf("ontology: relation %q range references unknown class %q", rName, rg)
			}
		}
		tb.Relations[rk] = domainonto.RelationSpec{Domain: r.Domain, Range: r.Range}
	}
	return tb, nil
}
