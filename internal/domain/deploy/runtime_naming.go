package deploy

import (
	"fmt"
	"regexp"
	"strings"
)

// runtime_naming.go — the ONE logical→physical name rule shared by runbook
// compile, preflight drift and reverse-engineer (CD-DEPLOY-REVERSE-ENGINEER-RUNTIME-NAME).

// ErrInvalidRuntimeName is a runtime name that is not a valid Cloud Run name.
// It wraps ErrManifestInvalid, so HTTP handlers map it to 422.
var ErrInvalidRuntimeName = fmt.Errorf("%w: invalid Cloud Run runtime name", ErrManifestInvalid)

// runtimeNameRe is the Cloud Run service and job name rule (1 to 63 characters).
var runtimeNameRe = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)

// ValidateRuntimeName rejects a name that is not a valid Cloud Run name. A name
// that starts with "-" must never reach a gcloud command line.
func ValidateRuntimeName(name string) error {
	if !runtimeNameRe.MatchString(name) {
		return fmt.Errorf("%w: %q does not match %s", ErrInvalidRuntimeName, name, runtimeNameRe)
	}
	return nil
}

// RuntimeNameSource tells which input decided a runtime name.
type RuntimeNameSource string

const (
	RuntimeNameFromManifest RuntimeNameSource = "manifest runtime_name"
	RuntimeNameFromOverride RuntimeNameSource = "workspace runtime_name_overrides"
	RuntimeNameFromPrefix   RuntimeNameSource = "workspace runtime_prefix + service"
	RuntimeNameFromService  RuntimeNameSource = "logical service name"
)

// RuntimeNaming is the orchestrator naming convention: the runtime_prefix and
// the runtime_name_overrides map of the governance scope workspace. Immutable.
type RuntimeNaming struct {
	prefix    string
	overrides map[string]string
}

// NewRuntimeNaming builds the convention. The overrides map is copied.
func NewRuntimeNaming(prefix string, overrides map[string]string) RuntimeNaming {
	cp := make(map[string]string, len(overrides))
	for k, v := range overrides {
		cp[k] = v
	}
	return RuntimeNaming{prefix: prefix, overrides: cp}
}

// Resolve returns the physical (Cloud Run) name of a manifest. Precedence:
// manifest runtime_name, then overrides[Service], then prefix+Service. Pure.
func (n RuntimeNaming) Resolve(m Manifest) string {
	if m.RuntimeName == "" {
		if ov := n.overrides[m.Service]; ov != "" {
			return ov
		}
	}
	return ResolveRuntimeName(m, n.prefix)
}

// Source returns the input that decides Resolve(m), in the same precedence.
func (n RuntimeNaming) Source(m Manifest) RuntimeNameSource {
	switch {
	case m.RuntimeName != "":
		return RuntimeNameFromManifest
	case n.overrides[m.Service] != "":
		return RuntimeNameFromOverride
	case n.prefix != "":
		return RuntimeNameFromPrefix
	}
	return RuntimeNameFromService
}

// ResolveChecked is Resolve plus ValidateRuntimeName. The error names the
// service and the input that produced the bad value.
func (n RuntimeNaming) ResolveChecked(m Manifest) (string, error) {
	name := n.Resolve(m)
	if err := ValidateRuntimeName(name); err != nil {
		return "", fmt.Errorf("service %q: runtime name from %s: %w", m.Service, n.Source(m), err)
	}
	return name, nil
}

// ParseRuntimeOverrides parses "logical=physical,logical2=physical2" (the
// workspace env runtime_name_overrides). Malformed pairs are ignored.
func ParseRuntimeOverrides(spec string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		if i := strings.IndexByte(pair, '='); i > 0 && i < len(pair)-1 {
			out[pair[:i]] = pair[i+1:]
		}
	}
	return out
}
