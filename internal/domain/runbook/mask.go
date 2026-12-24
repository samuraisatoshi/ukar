package runbook

import "regexp"

// secretPatterns are masked before any log text is sent to the LLM or persisted
// (org policy: never expose credentials/PII in plaintext).
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),                    // JWT
	regexp.MustCompile(`-----BEGIN [A-Z ]+PRIVATE KEY-----[\s\S]*?-----END [A-Z ]+PRIVATE KEY-----`),        // PEM
	regexp.MustCompile(`(?i)(api[_-]?key|token|secret|password|passwd|bearer)["'\s:=]+[A-Za-z0-9._\-/+]{8,}`), // key=value secrets
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`),                                                             // Google API key
	regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`),                               // email
	regexp.MustCompile(`\b\d{3}\.\d{3}\.\d{3}-\d{2}\b`),                                                      // CPF
	regexp.MustCompile(`\b\+?\d{2,3}[\s\-]?\(?\d{2}\)?[\s\-]?\d{4,5}[\s\-]?\d{4}\b`),                         // phone
}

// MaskSecrets replaces any secret-looking substring with [MASKED].
func MaskSecrets(s string) string {
	for _, re := range secretPatterns {
		s = re.ReplaceAllString(s, "[MASKED]")
	}
	return s
}
