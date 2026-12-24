package agentrules

import (
	"regexp"
	"strings"
)

// MinSentenceWords is the shortest sentence that the audit compares.
const MinSentenceWords = 6

var (
	listMarker  = regexp.MustCompile(`^(?:#{1,6}\s+|[-*+]\s+|\d+[.)]\s+|>\s*)+`)
	sentenceEnd = regexp.MustCompile(`[.!?](?:\s+|$)`)
	markup      = strings.NewReplacer("`", "", "**", "", "|", " ")
)

// Sentences returns the normalized sentences of a text that have at least MinSentenceWords words.
// Fenced code is skipped. A sentence is lower case, with single spaces and no markup.
func Sentences(text string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, s := range splitSentences(markup.Replace(listMarker.ReplaceAllString(t, ""))) {
			if n := normalize(s); len(strings.Fields(n)) >= MinSentenceWords {
				out = append(out, n)
			}
		}
	}
	return out
}

func splitSentences(line string) []string {
	var parts []string
	start := 0
	for _, loc := range sentenceEnd.FindAllStringIndex(line, -1) {
		parts = append(parts, line[start:loc[0]])
		start = loc[1]
	}
	return append(parts, line[start:])
}

func normalize(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.Trim(s, " .,;:!?-\"'")
}
