package raghttp

import "github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"

// snippetBrief is the brief rag.snippet answer: plain lines within the read
// budget and the next line to ask for (null at the end of the range).
type snippetBrief struct {
	Path  string `json:"path"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Next  *int   `json:"next"`
	Text  string `json:"text"`
}

// buildSnippetBrief packs lines (numbered from first) by the 120-line and char budget.
func buildSnippetBrief(path string, lines []string, first int, o wire.Opts) snippetBrief {
	b := snippetBrief{Path: path, Start: first, End: first - 1}
	room := o.Budget() - wire.Size(b) - 12
	b.Text, b.End = wire.PackLines(lines, first, o.Numbered, room, wire.ReadLines)
	if last := first + len(lines) - 1; b.End < last {
		next := b.End + 1
		b.Next = &next
	}
	return b
}
