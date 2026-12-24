package docsummary

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// DeriveCacheKey is the sha256 of the six inputs that define an answer. Each field has a length prefix, so field borders cannot shift.
// It trims the text fields and lower-cases lang. The hash must be set and the type must be valid.
func DeriveCacheKey(hash SourceHash, typ SummaryType, model, promptVersion, lang, need string) (CacheKey, error) {
	if hash.String() == "" {
		return CacheKey{}, invalid("cache key: source hash is empty")
	}
	if _, err := ParseSummaryType(string(typ)); err != nil {
		return CacheKey{}, fmt.Errorf("cache key: %w", err)
	}
	fields := []string{
		hash.String(),
		string(typ),
		strings.TrimSpace(model),
		strings.TrimSpace(promptVersion),
		strings.ToLower(strings.TrimSpace(lang)),
		strings.TrimSpace(need),
	}
	var b strings.Builder
	for _, f := range fields {
		fmt.Fprintf(&b, "%d:%s\n", len(f), f)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return NewCacheKey(hex.EncodeToString(sum[:]))
}
