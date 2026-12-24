package syshttp

import "regexp"

// redacted is the placeholder substituted for any matched secret material.
const redacted = "[REDACTED]"

// awsKeyRE matches AWS access key IDs (AKIA/ASIA + 16 base32 chars); the whole
// match is redacted. bearerRE and kvSecretRE keep the leading label/separator
// and redact only the value, so the output stays readable while the credential
// is masked.
var (
	awsKeyRE   = regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{16}`)
	bearerRE   = regexp.MustCompile(`(?i)(Bearer\s+)[A-Za-z0-9._\-]+`)
	kvSecretRE = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key)(\s*[=:]\s*)\S+`)
)

// SanitizeOutput masks secret material in a single line of command output
// before it is published over SSE (OWASP A09/CWE-532): AWS access keys, Bearer
// tokens, and password/secret/token/api_key key=value pairs are replaced with
// [REDACTED]. It is the chokepoint every streamed line passes through.
func SanitizeOutput(line string) string {
	line = awsKeyRE.ReplaceAllString(line, redacted)
	line = bearerRE.ReplaceAllString(line, "${1}"+redacted)
	line = kvSecretRE.ReplaceAllString(line, "${1}${2}"+redacted)
	return line
}
