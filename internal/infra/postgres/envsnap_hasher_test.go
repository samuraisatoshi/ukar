package postgres_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

var hasher = postgres.SHA256Hasher{}

func makeEntry(t *testing.T, key, val string) envsnap.EnvEntry {
	t.Helper()
	e, err := envsnap.NewEnvEntry(envsnap.EnvKey(key), val, envsnap.IsSensitiveKey(key))
	if err != nil {
		t.Fatalf("NewEnvEntry(%q): %v", key, err)
	}
	return e
}

// TestHasher_EmptySet: sha256("") = e3b0c44998fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855
func TestHasher_EmptySet(t *testing.T) {
	h, err := hasher.CanonicalHash(nil)
	if err != nil {
		t.Fatalf("CanonicalHash(nil): %v", err)
	}
	const want = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if string(h) != want {
		t.Errorf("empty hash: got %q, want %q", h, want)
	}
}

// TestHasher_BackslashN_vs_Newline: "foo\nbar" (literal backslash-n) must produce
// a different hash than "foo"+0x0A+"bar" (real newline). This verifies escape ordering.
func TestHasher_BackslashN_vs_Newline(t *testing.T) {
	literalBackslashN := []envsnap.EnvEntry{makeEntry(t, "FOO", "foo\\nbar")}
	realNewline := []envsnap.EnvEntry{makeEntry(t, "FOO", "foo\nbar")}

	h1, _ := hasher.CanonicalHash(literalBackslashN)
	h2, _ := hasher.CanonicalHash(realNewline)

	if h1 == h2 {
		t.Errorf("literal \\n and real newline must produce different hashes; both got %q", h1)
	}
}

// TestHasher_KeyOrder_Deterministic: inserting keys in different orders must produce the same hash.
func TestHasher_KeyOrder_Deterministic(t *testing.T) {
	e1 := []envsnap.EnvEntry{
		makeEntry(t, "Z_KEY", "z"),
		makeEntry(t, "A_KEY", "a"),
		makeEntry(t, "M_KEY", "m"),
	}
	e2 := []envsnap.EnvEntry{
		makeEntry(t, "A_KEY", "a"),
		makeEntry(t, "M_KEY", "m"),
		makeEntry(t, "Z_KEY", "z"),
	}

	h1, err1 := hasher.CanonicalHash(e1)
	h2, err2 := hasher.CanonicalHash(e2)
	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected errors: %v %v", err1, err2)
	}
	if h1 != h2 {
		t.Errorf("key order must not affect hash: %q vs %q", h1, h2)
	}
}

// TestHasher_BackslashEscapedFirst: backslash in value must be escaped before newline
// so that a key with value "\n" (1 backslash + n) differs from "\n" (newline).
func TestHasher_BackslashEscapedFirst(t *testing.T) {
	// value is: backslash followed by 'n' — should be escaped to \\n
	withBackslashN := []envsnap.EnvEntry{makeEntry(t, "KEY", `\n`)}
	// value is: real newline — should be escaped to \n
	withNewline := []envsnap.EnvEntry{makeEntry(t, "KEY", "\n")}

	h1, _ := hasher.CanonicalHash(withBackslashN)
	h2, _ := hasher.CanonicalHash(withNewline)

	if h1 == h2 {
		t.Error("backslash+n and real newline must hash differently (backslash escape must come first)")
	}
}

// TestHasher_OutputIsValidSnapshotHash: result must satisfy SnapshotHash.Validate().
func TestHasher_OutputIsValidSnapshotHash(t *testing.T) {
	h, err := hasher.CanonicalHash([]envsnap.EnvEntry{makeEntry(t, "APP_PORT", "8080")})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Validate(); err != nil {
		t.Errorf("output hash is not a valid SnapshotHash: %v", err)
	}
}
