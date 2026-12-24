// Package wire holds the wire contract v1 shared by the core HTTP handlers
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT): format, budgets, cuts and cursors.
package wire

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// Format is the requested answer shape.
type Format string

// The three answer shapes. Full is the HTTP default and keeps the legacy bytes.
const (
	FormatFull    Format = "full"
	FormatBrief   Format = "brief"
	FormatReceipt Format = "receipt"
)

// Budgets in characters of canonical JSON (tokens = chars/4).
const (
	ReceiptMaxChars = 240  // 60 tokens
	TotalMaxChars   = 6000 // 1,500 tokens for any default result
	UnchangedChars  = 80   // 20 tokens
	SearchCap       = 10   // hits per page
	ReadLines       = 120  // lines per brief read
	HitLineChars    = 120  // match line cut in file search hits
	HitTextChars    = 200  // text cut in rag/domainmap hits
	RAGDefaultTopK  = 5    // default top_k in brief rag searches
)

// Opts are the optional contract parameters every handler accepts.
type Opts struct {
	Format   string   `json:"format,omitempty"`
	IfHash   string   `json:"if_hash,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	Full     bool     `json:"full,omitempty"`
	MaxChars int      `json:"max_chars,omitempty"`
	Cursor   string   `json:"cursor,omitempty"`
	Preview  bool     `json:"preview,omitempty"`
	Numbered bool     `json:"numbered,omitempty"`
}

// Resolve returns the effective format: full=true or an empty format is full.
// The value itself is parsed by the shared shape.FromString.
func (o Opts) Resolve() (Format, error) {
	if o.Full {
		return FormatFull, nil
	}
	f, err := shape.FromString(strings.ToLower(strings.TrimSpace(o.Format)))
	if err != nil {
		return "", fmt.Errorf("format %q is not valid: use receipt, brief or full: %w", o.Format, err)
	}
	return Format(f), nil
}

// Budget returns the character budget for a default result: max_chars when
// smaller than the total cap, else the total cap.
func (o Opts) Budget() int {
	if o.MaxChars > 0 && o.MaxChars < TotalMaxChars {
		return o.MaxChars
	}
	return TotalMaxChars
}

// CursorHashLen is how many hex chars of the content hash a cursor carries.
const CursorHashLen = 8

// ErrCursorStale is the message of a cursor whose content hash no longer matches.
const ErrCursorStale = "cursor_stale: the file changed, repeat the search"

// PageCursor decodes the cursor "o<offset>.<hash8>" ("" is offset 0, no hash).
func (o Opts) PageCursor() (int, string, error) {
	if o.Cursor == "" {
		return 0, "", nil
	}
	bad := fmt.Errorf("cursor %q is not valid: pass the next value of the previous page", o.Cursor)
	off, hash, ok := strings.Cut(strings.TrimPrefix(o.Cursor, "o"), ".")
	if !strings.HasPrefix(o.Cursor, "o") || !ok || len(hash) != CursorHashLen {
		return 0, "", bad
	}
	n, err := strconv.Atoi(off)
	if err != nil || n < 0 {
		return 0, "", bad
	}
	return n, hash, nil
}

// CursorMatches reports whether a decoded cursor hash fits the current content hash.
func CursorMatches(cursorHash, contentHash string) bool {
	return cursorHash == "" || strings.HasPrefix(contentHash, cursorHash)
}

// NextCursor encodes the next page offset bound to the content hash, or nil at the end.
func NextCursor(next, total int, contentHash string) *string {
	if next >= total {
		return nil
	}
	h := contentHash
	if len(h) > CursorHashLen {
		h = h[:CursorHashLen]
	}
	c := "o" + strconv.Itoa(next) + "." + h
	return &c
}
