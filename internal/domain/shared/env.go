package shared

import "strings"

// Env identifies a deployment environment. Any non-empty, non-whitespace string
// is valid — workspaces may use custom envs such as "hml", "qa", or "sandbox-xyz".
type Env string

// Well-known canonical environment names. New canonical envs belong here so
// tooling can enumerate them; custom workspace envs need not be listed.
const (
	EnvDev     Env = "dev"
	EnvQA      Env = "qa"
	EnvHml     Env = "hml"
	EnvStaging Env = "staging"
	EnvProd    Env = "prod"
)

// WellKnownEnvs is the ordered set of canonical env names used in error hints
// and documentation. It is NOT an exhaustive allow-list — Valid() accepts any
// non-empty Env.
var WellKnownEnvs = []Env{EnvDev, EnvQA, EnvHml, EnvStaging, EnvProd}

// Valid reports whether e is a usable environment value (non-empty, non-whitespace).
// Sandboxes and custom workspace envs are permitted; only the empty string is rejected.
func (e Env) Valid() bool {
	return strings.TrimSpace(string(e)) != ""
}
