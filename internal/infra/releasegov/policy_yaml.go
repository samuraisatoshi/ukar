package releasegovinfra

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

// YAMLPolicyParser parses .ukar/release-policy.yaml onto DefaultPolicy with strict field checks.
type YAMLPolicyParser struct{}

// ParsePolicy unmarshals raw YAML bytes into a validated Policy.
func (YAMLPolicyParser) ParsePolicy(raw []byte) (releasegov.Policy, error) {
	p := releasegov.DefaultPolicy()
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return releasegov.Policy{}, fmt.Errorf("%w: %v", releasegov.ErrPolicyInvalid, err)
	}
	if err := p.Validate(); err != nil {
		return releasegov.Policy{}, err
	}
	return p, nil
}
