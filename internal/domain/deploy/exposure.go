package deploy

// exposure.go — cloud-neutral exposure of a live service and the declared auth mode (CD-DEPLOY-LIVE-INGRESS-AUTH).
// Rules: obsidian-vault/12-Scope-Docs/CD-DEPLOY-LIVE-INGRESS-AUTH.md. Unknown is never safe.

import "fmt"

// Exposure is where requests to a service can come from. The empty value is unknown.
type Exposure string

const (
	ExposureUnknown      Exposure = ""
	ExposureInternal     Exposure = "internal"
	ExposureLoadBalancer Exposure = "load_balancer" // not internal: a load balancer can be public
	ExposureInternet     Exposure = "internet"
)

// Tristate is a fact that a read can fail to settle. The empty value is unknown, so a zero value is never "false".
type Tristate string

const (
	TristateUnknown Tristate = ""
	TristateTrue    Tristate = "true"
	TristateFalse   Tristate = "false"
)

// AuthMode is how a manifest declares that callers are authenticated. The empty value is unknown.
type AuthMode string

const (
	AuthModeUnknown AuthMode = ""
	AuthModeIAM     AuthMode = "iam"    // the platform checks the caller identity
	AuthModeApp     AuthMode = "app"    // the application checks the caller
	AuthModePublic  AuthMode = "public" // no authentication, by intent
)

// ValidateAuthMode gives "" for a known or empty mode, else a problem text for Manifest.Validate.
func ValidateAuthMode(m AuthMode) string {
	switch m {
	case AuthModeUnknown, AuthModeIAM, AuthModeApp, AuthModePublic:
		return ""
	}
	return fmt.Sprintf("auth_mode %q: must be iam, app or public (empty means unknown)", string(m))
}
