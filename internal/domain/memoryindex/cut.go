package memoryindex

import "strings"

// Cut shortens a text to at most max characters. It cuts at a word boundary and ends with an ellipsis.
// A text that fits is returned with single spaces and no ellipsis. A max of 0 or less gives an empty text.
func Cut(text string, max int) string {
	t := strings.Join(strings.Fields(text), " ")
	r := []rune(t)
	if max <= 0 {
		return ""
	}
	if len(r) <= max {
		return t
	}
	kept := r[:max-1]
	if r[max-1] != ' ' {
		if i := strings.LastIndex(string(kept), " "); i > 0 {
			kept = []rune(string(kept)[:i])
		}
	}
	return strings.TrimRight(string(kept), " ,;:.-—–") + "…"
}
