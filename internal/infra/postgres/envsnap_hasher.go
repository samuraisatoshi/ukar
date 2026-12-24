package postgres

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

var _ envsnap.Hasher = SHA256Hasher{}

// SHA256Hasher implements envsnap.Hasher using algorithm sha256-sorted-kv-v1.
//
// Canonical format: keys sorted lexicographically; each entry encoded as
// "<escaped-key>=<escaped-value>\n". Escape order: backslash first, then newline,
// then carriage return — this ordering prevents "foo\nbar" (literal backslash-n)
// from colliding with "foo"+0x0A+"bar" (real newline).
type SHA256Hasher struct{}

// CanonicalHash computes the deterministic SHA-256 of an entry set.
func (SHA256Hasher) CanonicalHash(entries []envsnap.EnvEntry) (envsnap.SnapshotHash, error) {
	type kv struct{ k, v string }
	pairs := make([]kv, len(entries))
	for i, e := range entries {
		pairs[i] = kv{string(e.Key()), e.Value()}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })

	var b strings.Builder
	for _, p := range pairs {
		fmt.Fprintf(&b, "%s=%s\n", escapeKV(p.k), escapeKV(p.v))
	}

	sum := sha256.Sum256([]byte(b.String()))
	return envsnap.SnapshotHash(hex.EncodeToString(sum[:])), nil
}

// escapeKV encodes a key or value component.
// Order: backslash → \\, newline → \n, carriage return → \r.
func escapeKV(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	return s
}
