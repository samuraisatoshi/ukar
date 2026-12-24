package envsnap

import (
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

const (
	maxEntries      = 1000
	maxPayloadBytes = 1 << 20  // 1 MB
	maxValueBytes   = 32 << 10 // 32 KB
)

// EnvKey is a validated POSIX-style environment variable name.
type EnvKey string

var envKeyRE = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,255}$`)

// Validate checks that k is a valid POSIX env var name (uppercase + underscore, max 256 chars).
// All POSIX keys — including PATH, LD_PRELOAD, GOPATH — are permitted;
// this is a local software-governance tool, not a security sandbox.
func (k EnvKey) Validate() error {
	if !envKeyRE.MatchString(string(k)) {
		return ErrInvalidEnvKey
	}
	return nil
}

// sensitiveKeyRE matches env key names that likely hold credential material.
// Detection is by key name, not by value content.
// Limitation: non-Latin script key names are not matched.
var sensitiveKeyRE = regexp.MustCompile(
	`(?i)(secret|token|key|password|passwd|passphrase|auth|credential|cred|private|cert|pem|dsn|api|connection_string|database_url)`,
)

// IsSensitiveKey reports whether a key name suggests credential material.
// This is the single canonical source for sensitivity classification across the envsnap domain.
func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	return strings.HasPrefix(lower, "sec_") || sensitiveKeyRE.MatchString(lower)
}

// EnvEntry is an immutable key-value pair with pre-classified sensitivity.
// All fields are unexported; constructed via NewEnvEntry.
type EnvEntry struct {
	key       EnvKey
	value     string
	sensitive bool
}

// NewEnvEntry constructs a validated EnvEntry.
// sensitive is set by the caller (app layer) using IsSensitiveKey — domain does not auto-classify.
func NewEnvEntry(key EnvKey, value string, sensitive bool) (EnvEntry, error) {
	if err := key.Validate(); err != nil {
		return EnvEntry{}, err
	}
	if len(value) > maxValueBytes {
		return EnvEntry{}, ErrValueTooLarge
	}
	return EnvEntry{key: key, value: value, sensitive: sensitive}, nil
}

func (e EnvEntry) Key() EnvKey   { return e.key }
func (e EnvEntry) Sensitive() bool { return e.sensitive }

// Value returns the plaintext value — only called by infra (storage, hashing).
func (e EnvEntry) Value() string { return e.value }

// Masked returns shared.MaskedValue for sensitive entries, plaintext otherwise.
func (e EnvEntry) Masked() string {
	return shared.SecretRef{Sensitive: e.sensitive}.Masked(e.value)
}

// validateEntries checks the aggregate constraints across all entries.
func validateEntries(entries []EnvEntry) error {
	if len(entries) > maxEntries {
		return ErrTooManyEntries
	}
	total := 0
	for _, e := range entries {
		total += len(string(e.key)) + len(e.value)
	}
	if total > maxPayloadBytes {
		return ErrPayloadTooLarge
	}
	return nil
}

// copyEntries returns a defensive copy of the entry slice.
func copyEntries(src []EnvEntry) []EnvEntry {
	if len(src) == 0 {
		return []EnvEntry{}
	}
	dst := make([]EnvEntry, len(src))
	copy(dst, src)
	return dst
}
