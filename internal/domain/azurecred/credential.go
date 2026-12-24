// Package azurecred defines the Azure credential management domain.
//
// Security invariants (OWASP A02 / NIST SP 800-63B):
//   - Raw credential values are NEVER stored in aggregates, logs, or HTTP responses.
//   - All outputs use Mask() to show only a safe preview.
//   - EqualConstantTime() prevents timing-oracle attacks on token comparison.
package azurecred

import (
	"crypto/subtle"
	"strings"
	"time"
)

// CredentialType classifies the authentication mechanism.
type CredentialType string

const (
	CredentialTypePAT  CredentialType = "pat"
	CredentialTypeSSH  CredentialType = "ssh"
	CredentialTypeMSAL CredentialType = "msal"
)

// ValidTypes is the exhaustive set of supported credential types.
var ValidTypes = map[CredentialType]struct{}{
	CredentialTypePAT:  {},
	CredentialTypeSSH:  {},
	CredentialTypeMSAL: {},
}

// CredentialStatus is the read model returned by status queries.
// Raw values are never included — only masked previews.
type CredentialStatus struct {
	Type        CredentialType `json:"type"`
	Valid       bool           `json:"valid"`
	MaskedValue string         `json:"masked_value"`
	ExpiresAt   *time.Time     `json:"expires_at,omitempty"`
	Scopes      []string       `json:"scopes,omitempty"`
	Message     string         `json:"message"`
}

// RotateInstruction is the response from a rotate operation.
type RotateInstruction struct {
	Type            CredentialType `json:"type"`
	VerificationURI string         `json:"verification_uri,omitempty"`
	UserCode        string         `json:"user_code,omitempty"`
	PublicKey       string         `json:"public_key,omitempty"`
	Message         string         `json:"message"`
	ExpiresInSec    int            `json:"expires_in_sec,omitempty"`
}

// TestResult is the response from an active connectivity test.
type TestResult struct {
	Type      CredentialType `json:"type"`
	OK        bool           `json:"ok"`
	LatencyMs int64          `json:"latency_ms"`
	OrgName   string         `json:"org_name,omitempty"`
	UserName  string         `json:"user_name,omitempty"`
	Message   string         `json:"message"`
}

// Mask returns a safe display representation of a credential value.
// Shows at most the first 4 and last 4 characters; middle replaced with ***.
// Never returns the raw value.
func Mask(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 {
		return "(not configured)"
	}
	if len(raw) <= 8 {
		return "***"
	}
	return raw[:4] + "***" + raw[len(raw)-4:]
}

// EqualConstantTime compares two strings in constant time to prevent timing attacks.
func EqualConstantTime(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
