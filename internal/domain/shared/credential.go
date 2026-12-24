package shared

// MaskedValue is the canonical placeholder for sensitive values in any
// presentation context (HTTP responses, logs, diagrams). All domain packages
// must reference this constant instead of defining their own "***" literals.
const MaskedValue = "***"

// SecretRef marks a value as sensitive and provides consistent masking.
// Embed or reference SecretRef in any struct that holds a sensitive field
// (e.g. iac.ConfigKey, deploy.EnvVar, envsnap.EnvEntry).
type SecretRef struct {
	Sensitive bool
}

// Masked returns MaskedValue when the ref is sensitive, otherwise returns v.
func (s SecretRef) Masked(v string) string {
	if s.Sensitive {
		return MaskedValue
	}
	return v
}
