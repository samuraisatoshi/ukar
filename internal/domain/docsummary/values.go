// Package docsummary is the domain of the doc_summarize tool: a short, grounded summary of a
// document, so that an agent can tell whether it is the one it needs. It imports the standard
// library only. Design: obsidian-vault/14-Domain-Design/doc-summarize-design.md.
package docsummary

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ErrInvalid is wrapped by every error that a constructor returns for a bad value.
var ErrInvalid = errors.New("docsummary: invalid value")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// SummaryType is the kind of summary that an agent asks for.
type SummaryType string

const (
	TypeOverview SummaryType = "overview"
	TypeSections SummaryType = "sections"
	TypeFit      SummaryType = "fit"
)

// ParseSummaryType accepts the three type names in lower case.
func ParseSummaryType(s string) (SummaryType, error) {
	switch t := SummaryType(s); t {
	case TypeOverview, TypeSections, TypeFit:
		return t, nil
	}
	return "", invalid("type %q is not one of overview, sections, fit", s)
}

// UsesModel reports whether the type needs a model. The sections type is deterministic.
func (t SummaryType) UsesModel() bool { return t != TypeSections }

// Verdict is the answer of the fit type.
type Verdict string

const (
	VerdictYes     Verdict = "yes"
	VerdictPartial Verdict = "partial"
	VerdictNo      Verdict = "no"
)

// ParseVerdict accepts yes, partial and no.
func ParseVerdict(s string) (Verdict, error) {
	switch v := Verdict(s); v {
	case VerdictYes, VerdictPartial, VerdictNo:
		return v, nil
	}
	return "", invalid("verdict %q is not one of yes, partial, no", s)
}

// Range is a valid pair of line numbers of a source: 1 <= start <= end.
type Range struct{ start, end int }

// NewRange checks the two numbers.
func NewRange(start, end int) (Range, error) {
	if start < 1 {
		return Range{}, invalid("range start must be at least 1, got %d", start)
	}
	if end < start {
		return Range{}, invalid("range end %d is before range start %d", end, start)
	}
	return Range{start: start, end: end}, nil
}

func (r Range) Start() int { return r.start }
func (r Range) End() int   { return r.end }

// RefIn builds the ref of this range inside the source ref base, for example ref:file:a.go#L3-9.
func (r Range) RefIn(base string) string { return fmt.Sprintf("%s#L%d-%d", base, r.start, r.end) }

func (r Range) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Start int `json:"start"`
		End   int `json:"end"`
	}{r.start, r.end})
}

// MaxTitleRunes is the longest section title.
const MaxTitleRunes = 200

// Section is a titled range of a source.
type Section struct {
	title string
	rng   Range
}

// NewSection trims the title and checks it.
func NewSection(title string, r Range) (Section, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Section{}, invalid("section title is empty")
	}
	if n := utf8.RuneCountInString(title); n > MaxTitleRunes {
		return Section{}, invalid("section title has %d characters, the limit is %d", n, MaxTitleRunes)
	}
	if r == (Range{}) {
		return Section{}, invalid("section range is empty")
	}
	return Section{title: title, rng: r}, nil
}

func (s Section) Title() string { return s.title }
func (s Section) Range() Range  { return s.rng }

func (s Section) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Title string `json:"title"`
		Range Range  `json:"range"`
	}{s.title, s.rng})
}

// MaxNeedRunes is the longest need.
const MaxNeedRunes = 500

// Need is what an agent looks for in a document.
type Need struct{ text string }

// NewNeed trims the text and checks it.
func NewNeed(text string) (Need, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Need{}, invalid("need is empty")
	}
	if n := utf8.RuneCountInString(text); n > MaxNeedRunes {
		return Need{}, invalid("need has %d characters, the limit is %d", n, MaxNeedRunes)
	}
	return Need{text: text}, nil
}

func (n Need) String() string { return n.text }

// SourceHash is the sha256 of the source text, as 64 lower case hex characters.
type SourceHash struct{ hex string }

// HashOf computes the hash of a text.
func HashOf(text string) SourceHash {
	sum := sha256.Sum256([]byte(text))
	return SourceHash{hex: hex.EncodeToString(sum[:])}
}

// NewSourceHash checks a hash that came from outside.
func NewSourceHash(h string) (SourceHash, error) {
	if len(h) != 64 {
		return SourceHash{}, invalid("source hash has %d characters, it needs 64", len(h))
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return SourceHash{}, invalid("source hash has the character %q, it needs lower case hex", c)
		}
	}
	return SourceHash{hex: h}, nil
}

func (h SourceHash) String() string { return h.hex }

func (h SourceHash) MarshalJSON() ([]byte, error) { return json.Marshal(h.hex) }
