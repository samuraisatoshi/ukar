package chunker_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

// doc is a convenience constructor for test Documents.
func doc(id, text string, meta map[string]string) rag.Document {
	return rag.Document{ID: id, Source: "test", Text: text, Metadata: meta}
}

// TestMultipleChunks verifies that text longer than Size produces multiple
// chunks with correct IDs, ascending Index ordering, and accurate overlap.
func TestMultipleChunks(t *testing.T) {
	// size=4, overlap=1 → step=3; "abcdefgh" (8 runes)
	// windows: [0,4)="abcd", [3,7)="defg", [6,8)="gh"
	c := chunker.New(4, 1)
	d := doc("D1", "abcdefgh", nil)

	chunks := c.Chunk(d)

	if len(chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(chunks))
	}

	// Ascending index
	for i, ch := range chunks {
		if ch.Index != i {
			t.Errorf("chunk[%d].Index = %d, want %d", i, ch.Index, i)
		}
		wantID := "D1#" + itoa(i)
		if ch.ID != wantID {
			t.Errorf("chunk[%d].ID = %q, want %q", i, ch.ID, wantID)
		}
		if ch.DocID != "D1" {
			t.Errorf("chunk[%d].DocID = %q, want \"D1\"", i, ch.DocID)
		}
	}

	// Verify expected texts
	wantTexts := []string{"abcd", "defg", "gh"}
	for i, want := range wantTexts {
		if chunks[i].Text != want {
			t.Errorf("chunk[%d].Text = %q, want %q", i, chunks[i].Text, want)
		}
	}

	// Overlap assertion: last Overlap runes of chunk i == first Overlap runes of chunk i+1
	overlap := c.Overlap
	for i := 0; i < len(chunks)-1; i++ {
		tail := []rune(chunks[i].Text)
		head := []rune(chunks[i+1].Text)

		if len(tail) < overlap || len(head) < overlap {
			continue // last chunk may be shorter; skip if either side is smaller
		}

		tailSuffix := string(tail[len(tail)-overlap:])
		headPrefix := string(head[:overlap])
		if tailSuffix != headPrefix {
			t.Errorf("overlap mismatch between chunk %d and %d: tail suffix %q != head prefix %q",
				i, i+1, tailSuffix, headPrefix)
		}
	}
}

// TestSingleChunkShorterThanSize verifies that text shorter than Size yields
// exactly one chunk carrying the full text.
func TestSingleChunkShorterThanSize(t *testing.T) {
	c := chunker.New(100, 0)
	d := doc("D2", "hello", nil)

	chunks := c.Chunk(d)

	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	if chunks[0].Text != "hello" {
		t.Errorf("Text = %q, want %q", chunks[0].Text, "hello")
	}
	if chunks[0].Index != 0 {
		t.Errorf("Index = %d, want 0", chunks[0].Index)
	}
	if chunks[0].ID != "D2#0" {
		t.Errorf("ID = %q, want %q", chunks[0].ID, "D2#0")
	}
}

// TestEmptyTextReturnsNil verifies the contract: empty Text → nil slice.
func TestEmptyTextReturnsNil(t *testing.T) {
	c := chunker.New(10, 0)
	d := doc("D3", "", nil)

	chunks := c.Chunk(d)

	if chunks != nil {
		t.Errorf("expected nil, got %v", chunks)
	}
}

// TestMetadataCopyIsolation verifies that mutating one chunk's Metadata does
// not affect sibling chunks or the original Document.Metadata.
func TestMetadataCopyIsolation(t *testing.T) {
	meta := map[string]string{"author": "alice", "lang": "en"}
	// size=3, overlap=0 → 3 chunks from "abcdefghi"
	c := chunker.New(3, 0)
	d := doc("D4", "abcdefghi", meta)

	chunks := c.Chunk(d)
	if len(chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(chunks))
	}

	// Mutate chunk[0]'s Metadata
	chunks[0].Metadata["author"] = "bob"
	chunks[0].Metadata["extra"] = "injected"

	// Sibling chunks must be unaffected
	for i := 1; i < len(chunks); i++ {
		if chunks[i].Metadata["author"] != "alice" {
			t.Errorf("chunk[%d].Metadata[author] = %q after mutating chunk[0]; want \"alice\"",
				i, chunks[i].Metadata["author"])
		}
		if _, ok := chunks[i].Metadata["extra"]; ok {
			t.Errorf("chunk[%d].Metadata has unexpected key \"extra\"", i)
		}
	}

	// Original doc.Metadata must be unaffected
	if meta["author"] != "alice" {
		t.Errorf("doc.Metadata[author] = %q after mutating chunk[0]; want \"alice\"", meta["author"])
	}
	if _, ok := meta["extra"]; ok {
		t.Error("doc.Metadata has unexpected key \"extra\"")
	}
}

// TestNilMetadataStaysNil verifies that a Document with nil Metadata produces
// chunks whose Metadata is also nil (not an allocated empty map).
func TestNilMetadataStaysNil(t *testing.T) {
	c := chunker.New(5, 0)
	d := doc("D5", "hello world", nil)

	chunks := c.Chunk(d)
	for i, ch := range chunks {
		if ch.Metadata != nil {
			t.Errorf("chunk[%d].Metadata = %v, want nil", i, ch.Metadata)
		}
	}
}

// TestMultibyteRunesNeverSplitMidRune verifies that chunks produced from text
// containing multibyte characters are always valid UTF-8 and that no rune is
// split across a chunk boundary.
func TestMultibyteRunesNeverSplitMidRune(t *testing.T) {
	// Each of these characters is encoded as 2 or more bytes in UTF-8.
	text := "áéíóú🚀语言"
	runeCount := utf8.RuneCountInString(text)

	c := chunker.New(3, 1) // size=3, overlap=1 → step=2

	d := doc("D6", text, nil)
	chunks := c.Chunk(d)

	if len(chunks) == 0 {
		t.Fatal("expected at least one chunk")
	}

	// Every chunk must be valid UTF-8
	for i, ch := range chunks {
		if !utf8.ValidString(ch.Text) {
			t.Errorf("chunk[%d].Text is not valid UTF-8: %q", i, ch.Text)
		}
	}

	// Reconstruct the full rune sequence from the non-overlapping portions and
	// verify total rune coverage. For size=3/overlap=1/step=2 we cannot simply
	// concatenate, so instead verify that the first chunk starts at rune 0 and
	// the last chunk ends at rune runeCount-1.
	allRunes := []rune(text)

	firstChunkRunes := []rune(chunks[0].Text)
	if firstChunkRunes[0] != allRunes[0] {
		t.Errorf("first chunk doesn't start with first rune")
	}

	lastChunkRunes := []rune(chunks[len(chunks)-1].Text)
	if lastChunkRunes[len(lastChunkRunes)-1] != allRunes[runeCount-1] {
		t.Errorf("last chunk doesn't end with last rune")
	}
}

// TestOverlapClamping verifies New's clamping rules.
func TestOverlapClamping(t *testing.T) {
	// overlap >= size → size/4
	c := chunker.New(8, 8)
	if c.Overlap != 2 { // 8/4 = 2
		t.Errorf("expected overlap clamped to 2, got %d", c.Overlap)
	}

	// size <= 0 → 512
	c2 := chunker.New(0, 0)
	if c2.Size != 512 {
		t.Errorf("expected size defaulted to 512, got %d", c2.Size)
	}

	// overlap < 0 → 0
	c3 := chunker.New(10, -5)
	if c3.Overlap != 0 {
		t.Errorf("expected overlap clamped to 0, got %d", c3.Overlap)
	}
}

// TestExactSizeText verifies that text whose rune count exactly equals Size
// yields exactly one chunk.
func TestExactSizeText(t *testing.T) {
	c := chunker.New(5, 0)
	d := doc("D7", "hello", nil)

	chunks := c.Chunk(d)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk for text == size, got %d", len(chunks))
	}
	if chunks[0].Text != "hello" {
		t.Errorf("Text = %q, want \"hello\"", chunks[0].Text)
	}
}

// TestAscendingIndexOrdering verifies chunk ordering for a longer document.
func TestAscendingIndexOrdering(t *testing.T) {
	c := chunker.New(5, 2)
	// 20 runes → step=3 → windows: 0,3,6,9,12,15; last starts at 15 (end=20)
	d := doc("D8", strings.Repeat("ab", 10), nil)

	chunks := c.Chunk(d)
	for i, ch := range chunks {
		if ch.Index != i {
			t.Errorf("chunk[%d].Index = %d, want %d (ascending order violated)", i, ch.Index, i)
		}
	}
}

// itoa is a local helper to avoid importing strconv in test file directly.
func itoa(n int) string {
	buf := [20]byte{}
	pos := len(buf)
	if n == 0 {
		return "0"
	}
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[pos:])
}
