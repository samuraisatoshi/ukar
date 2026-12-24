package memoryindex

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// CharsPerToken is the estimate of the UKAR: one token is 4 characters.
const CharsPerToken = 4

// Budget limits the index. A limit of 0 means no limit.
type Budget struct {
	MaxTokens    int
	MaxLineChars int
}

// DefaultBudget holds the limits of the card CD-AGENT-RULES-SINGLE-SOURCE for the memory index.
// The owner moved the index from 2,000 to 2,400 tokens, so that the total loaded at start stays under 4,000.
func DefaultBudget() Budget { return Budget{MaxTokens: 2400, MaxLineChars: 120} }

// Overrun is a limit that the index breaks.
type Overrun struct {
	What string
	Got  int
	Max  int
}

// Tokens estimates the tokens of a text: the characters divided by 4, rounded up.
func Tokens(text string) int {
	return (utf8.RuneCountInString(text) + CharsPerToken - 1) / CharsPerToken
}

// CheckBudget returns the limits that the index breaks: the tokens, and each line that is too long.
func CheckBudget(index string, b Budget) []Overrun {
	var out []Overrun
	if t := Tokens(index); b.MaxTokens > 0 && t > b.MaxTokens {
		out = append(out, Overrun{What: "tokens", Got: t, Max: b.MaxTokens})
	}
	if b.MaxLineChars > 0 {
		for i, line := range strings.Split(index, "\n") {
			if n := utf8.RuneCountInString(line); n > b.MaxLineChars {
				out = append(out, Overrun{What: fmt.Sprintf("characters of line %d", i+1), Got: n, Max: b.MaxLineChars})
			}
		}
	}
	return out
}
