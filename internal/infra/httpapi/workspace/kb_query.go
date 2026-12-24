package wshttp

import "strings"

var stopWordsPTEN = map[string]bool{
	"a": true, "o": true, "e": true, "de": true, "da": true, "do": true, "em": true,
	"para": true, "com": true, "que": true, "se": true, "na": true, "no": true,
	"por": true, "uma": true, "um": true, "the": true, "of": true, "in": true,
	"for": true, "with": true, "and": true, "to": true,
}

// buildKBQuery converts card title + description into a compact search query
// by removing stop words and limiting to 15 tokens. Returns title unchanged
// when fewer than 3 meaningful tokens are found.
func buildKBQuery(title, description string) string {
	tokens := strings.Fields(strings.ToLower(title + " " + description))
	var kept []string
	for _, t := range tokens {
		t = strings.Trim(t, ".,;:!?\"'()-")
		if len(t) >= 3 && !stopWordsPTEN[t] {
			kept = append(kept, t)
		}
		if len(kept) == 15 {
			break
		}
	}
	if len(kept) < 3 {
		return title
	}
	return strings.Join(kept, " ")
}
