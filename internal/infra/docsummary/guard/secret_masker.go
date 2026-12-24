package guard

import (
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// SecretMasker is the SecretMasker adapter. It replaces credentials in a text with [MASKED].
// It has no state and it is safe for concurrent use.
type SecretMasker struct{}

var _ ds.SecretMasker = (*SecretMasker)(nil)

// NewSecretMasker builds the masker.
func NewSecretMasker() *SecretMasker { return &SecretMasker{} }

// Mask replaces PEM blocks and JWTs in the whole text, then the other secrets line by line.
// Text that holds no secret comes back unchanged. Masking a masked text gives the same text.
func (m *SecretMasker) Mask(text string) string {
	text = maskPEMBlocks(text)
	text = jwtToken.ReplaceAllString(text, maskedText)
	return maskHintedLines(text)
}

// maskPEMBlocks masks each block from its BEGIN line to its END line. A BEGIN line with no END line masks to the end.
func maskPEMBlocks(text string) string {
	var sb strings.Builder
	rest, found := text, false
	for {
		begin := pemBegin.FindStringIndex(rest)
		if begin == nil {
			break
		}
		found = true
		sb.WriteString(rest[:begin[0]])
		sb.WriteString(maskedText)
		tail := rest[begin[1]:]
		end := pemEnd.FindStringIndex(tail)
		if end == nil {
			return sb.String()
		}
		rest = tail[end[1]:]
	}
	if !found {
		return text
	}
	sb.WriteString(rest)
	return sb.String()
}

// maskHintedLines runs the line patterns on each line that holds a hint. The other lines stay as they are.
func maskHintedLines(text string) string {
	lower := asciiLower(text)
	var sb strings.Builder
	sb.Grow(len(text))
	for pos := 0; pos < len(text); {
		end := len(text)
		if i := strings.IndexByte(text[pos:], '\n'); i >= 0 {
			end = pos + i + 1
		}
		line := text[pos:end]
		if containsAny(lower[pos:end], lineHints) {
			line = maskLine(line, lower[pos:end])
		}
		sb.WriteString(line)
		pos = end
	}
	return sb.String()
}

// maskLine applies the rules that pass their checks. lowerLine is the lower case form of the line before any rule runs.
// A rule keeps the key text, so a stale lowerLine never hides a hint from a later rule.
func maskLine(line, lowerLine string) string {
	for _, rule := range lineRules {
		if !containsAny(lowerLine, rule.hints) || (rule.quote != "" && !strings.Contains(line, rule.quote)) {
			continue
		}
		line = rule.re.ReplaceAllString(line, rule.repl)
	}
	return line
}

func containsAny(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// asciiLower lower cases the letters A to Z only, so that every byte keeps its index.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
