package dmapp

// sec_roles.go — loads the security role rules (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

type secRoleFile struct {
	Version    int                          `yaml:"version"`
	Frameworks []domainmap.SecRoleFramework `yaml:"frameworks"`
}

// ParseSecRoleRules decodes a rule file, refuses an unknown key and compiles the rules.
func ParseSecRoleRules(raw []byte) (domainmap.SecRoleRules, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var f secRoleFile
	if err := dec.Decode(&f); err != nil {
		return domainmap.SecRoleRules{}, fmt.Errorf("%w: decode: %v", domainmap.ErrSecRoleRulesInvalid, err)
	}
	if f.Version != 1 {
		return domainmap.SecRoleRules{}, fmt.Errorf("%w: unknown version %d", domainmap.ErrSecRoleRulesInvalid, f.Version)
	}
	rules, err := domainmap.CompileSecRoleRules(f.Frameworks)
	if err != nil {
		return domainmap.SecRoleRules{}, err
	}
	sum := sha256.Sum256(raw)
	return rules.WithHash(hex.EncodeToString(sum[:])), nil
}

// DefaultSecRoleRules gives the rules embedded from internal/ontology/sec-roles.yaml.
func DefaultSecRoleRules() (domainmap.SecRoleRules, error) {
	r, err := ParseSecRoleRules(ontology.SecRolesYAML)
	if err != nil {
		return domainmap.SecRoleRules{}, fmt.Errorf("embedded internal/ontology/sec-roles.yaml: %w", err)
	}
	return r, nil
}
