// Package security provides shared security utilities: secret detection and value masking.
package security

import "strings"

// sensitiveKeywords marks key names that likely hold credential material.
var sensitiveKeywords = []string{
	"password", "passwd", "secret", "token", "api_key", "apikey",
	"credential", "private", "auth", "jwt", "bearer", "access_key",
	"secret_key", "private_key", "client_secret", "encryption_key",
}

// IsSecretKey reports whether the key name suggests credential material.
// Case-insensitive prefix/substring match against known sensitive terms.
func IsSecretKey(key string) bool {
	lower := strings.ToLower(key)
	for _, kw := range sensitiveKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// MaskValue returns "****" if IsSecretKey(key) is true, otherwise value as-is.
func MaskValue(key, value string) string {
	if IsSecretKey(key) {
		return "****"
	}
	return value
}
