package domainmap

import "strings"

const maxQueryLen = 500

// injectionPatterns lists known prompt-injection phrases that must be rejected.
var injectionPatterns = []string{
	"ignore previous",
	"ignore prior",
	"system:",
	"forget your",
	"disregard",
	"override instructions",
	"new instructions",
}

// SanitizeRAGQuery validates and normalises a natural-language RAG query.
//
// Rules applied in order:
//  1. Blank query → ErrEmptyQuery (400)
//  2. Truncate to maxQueryLen (500) characters
//  3. Strip ASCII control characters (keep \n and \t)
//  4. Reject known prompt-injection patterns → ErrQueryInjection (422)
//
// Returns the sanitised query or a domain error.
func SanitizeRAGQuery(q string) (string, error) {
	if strings.TrimSpace(q) == "" {
		return "", ErrEmptyQuery
	}
	if len(q) > maxQueryLen {
		q = q[:maxQueryLen]
	}
	q = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, q)
	lower := strings.ToLower(q)
	for _, p := range injectionPatterns {
		if strings.Contains(lower, p) {
			return "", ErrQueryInjection
		}
	}
	return q, nil
}
