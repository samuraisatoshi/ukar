package memoryindex

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// Sum is the SHA-256 of a text, in hex. It is the version of an index.
func Sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// Snapshot is the index file at one moment: its text and its version. A missing file has Exists false and no version.
type Snapshot struct {
	Text   string
	SHA256 string
	Exists bool
}

// SnapshotOf is the snapshot of an existing index text.
func SnapshotOf(text string) Snapshot { return Snapshot{Text: text, SHA256: Sum(text), Exists: true} }

// IndexSize is the size of an index text.
type IndexSize struct {
	Chars  int
	Tokens int
	Lines  int
}

// Measure gives the characters, the tokens and the lines of an index text.
// A last line with no new line at its end counts as a line.
func Measure(text string) IndexSize {
	lines := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		lines++
	}
	return IndexSize{Chars: utf8.RuneCountInString(text), Tokens: Tokens(text), Lines: lines}
}
