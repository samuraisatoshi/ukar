package shape

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxReceiptChars is the receipt budget: 60 tokens at 4 characters each.
const MaxReceiptChars = 240

// MaxErrorChars caps an error text in a receipt or brief answer.
const MaxErrorChars = 1600

// revHexChars is the length of a rev: the first hex chars of a sha256.
const revHexChars = 12

// Receipt is the answer to a mutation. It never carries the input or the stored object.
type Receipt struct {
	OK        bool     `json:"ok"`
	ID        string   `json:"id,omitempty"`
	Status    string   `json:"status,omitempty"`
	Rev       string   `json:"rev,omitempty"`
	N         *int     `json:"n,omitempty"`
	IDs       []string `json:"ids,omitempty"`
	ReportRef string   `json:"report_ref,omitempty"`
	Align     *float64 `json:"align,omitempty"`
	Warn      string   `json:"warn,omitempty"`
}

// Unchanged is the answer to a read whose if_rev equals the current rev.
type Unchanged struct {
	Unchanged bool   `json:"unchanged"`
	Rev       string `json:"rev"`
}

// Count returns a pointer for Receipt.N.
func Count(n int) *int { return &n }

// Size is the length in characters of the receipt's JSON form.
func (r Receipt) Size() int {
	raw, err := json.Marshal(r)
	if err != nil {
		return 0
	}
	return utf8.RuneCount(raw)
}

// Rev is an opaque content revision: the first 12 hex chars of the sha256 of
// the canonical JSON (sorted keys) of v. Any content change changes it.
func Rev(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("rev: marshal: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return "", fmt.Errorf("rev: decode: %w", err)
	}
	canonical, err := json.Marshal(generic) // maps marshal with sorted keys
	if err != nil {
		return "", fmt.Errorf("rev: canonical: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])[:revHexChars], nil
}

// CutText keeps s within max characters; a cut ends with a marker of the dropped count.
func CutText(s string, max int) string {
	n := utf8.RuneCountInString(s)
	if n <= max {
		return s
	}
	runes := []rune(s)
	for keep := max; keep > 0; keep-- {
		marker := fmt.Sprintf(" …[cut %d chars]", n-keep)
		if keep+utf8.RuneCountInString(marker) <= max {
			return string(runes[:keep]) + marker
		}
	}
	return string(runes[:max])
}

// OneLine flattens s to one line and cuts it to max characters (list rows).
func OneLine(s string, max int) string {
	flat := strings.Join(strings.Fields(strings.ReplaceAll(s, "|", "/")), " ")
	if utf8.RuneCountInString(flat) <= max {
		return flat
	}
	return string([]rune(flat)[:max-1]) + "…"
}
