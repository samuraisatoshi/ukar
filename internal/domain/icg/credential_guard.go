package icg

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// credentialShapePatterns match the SHAPE of a value, not the name of the key
// holding it — deciding by key name was tried first and rejected: an audit of
// all 667 entities across dev/qa/prod/smoke-ep115 found keys like
// secret_env_vars (Secret Manager reference names, not values) and
// connection_string (an SRV hostname with no embedded userinfo) that would
// have been false positives under a key-name denylist. See
// cards/scope/CD-ICG-SECRET-REDACTION-HARDENING.md for the full audit.
var credentialShapePatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN (RSA |EC |)PRIVATE KEY-----`),
	regexp.MustCompile(`://[^/\s:@]+:[^/\s@]+@`),                           // URI with embedded user:pass@
	regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`), // JWT-shaped (header.payload.signature)
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`),                           // Google API key
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),                                 // AWS access key ID
}

// ValidateNoCredentialShapedValues walks every string value in metadata
// (including nested objects/arrays, e.g. secret_env_vars' inner map) and
// returns ErrCredentialShapedMetadata wrapped with the offending key's path
// the moment any value matches a known credential shape. nil metadata or
// metadata with no string values is always valid.
func ValidateNoCredentialShapedValues(metadata json.RawMessage) error {
	if len(metadata) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(metadata, &v); err != nil {
		return nil // malformed JSON is a different validation's problem, not this one's
	}
	return walkForCredentialShapes(v, "")
}

func walkForCredentialShapes(v any, path string) error {
	switch val := v.(type) {
	case string:
		for _, re := range credentialShapePatterns {
			if re.MatchString(val) {
				return fmt.Errorf("%w: key %q", ErrCredentialShapedMetadata, path)
			}
		}
	case map[string]any:
		for k, child := range val {
			childPath := k
			if path != "" {
				childPath = path + "." + k
			}
			if err := walkForCredentialShapes(child, childPath); err != nil {
				return err
			}
		}
	case []any:
		for i, child := range val {
			if err := walkForCredentialShapes(child, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}
