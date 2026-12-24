package memoryindex

import (
	"sort"
	"strings"
)

// DefaultHookChars is the length of the description in a line of the index.
const DefaultHookChars = 40

// DefaultHeader is the start of the index.
const DefaultHeader = "# Memory index\n\nOne line for each memory. The topic file holds the detail.\nStore no project status here: it lives in the kanban and in the workspace KB. The rules are in ukar://agents.\n"

// Options set how the index is rendered. A Shape that is empty is ShapePlain.
// Render uses HookChars. A rebuild with a FitMax above 0 picks the HookChars itself: the longest hook, up to FitMax, that fits the budget.
type Options struct {
	HookChars int
	MaxLine   int
	Header    string
	Shape     Shape
	FitMax    int
}

// DefaultOptions are the options of the card CD-AGENT-RULES-SINGLE-SOURCE, with the plain shape and the fit of CD-MEMORY-OLLAMA-OPTIMIZER.
func DefaultOptions() Options {
	return Options{HookChars: DefaultHookChars, MaxLine: DefaultMaxLine, Header: DefaultHeader, Shape: ShapePlain, FitMax: MaxHookChars}
}

var headings = map[Kind]string{
	KindUser:      "## About the user",
	KindFeedback:  "## Feedback",
	KindReference: "## Reference",
	KindProject:   "## Project",
}

// Render builds the text of the index: the header, then one section for each kind that has entries.
// The entries of a section are sorted by name, so the same entries always give the same text.
func Render(entries []Entry, o Options) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(o.Header, "\n"))
	b.WriteString("\n")
	for _, k := range Kinds() {
		var es []Entry
		for _, e := range entries {
			if e.kind == k {
				es = append(es, e)
			}
		}
		if len(es) == 0 {
			continue
		}
		sort.Slice(es, func(i, j int) bool {
			if es[i].name != es[j].name {
				return es[i].name < es[j].name
			}
			return es[i].file < es[j].file
		})
		b.WriteString("\n" + headings[k] + "\n")
		for _, e := range es {
			b.WriteString(e.LineFor(o) + "\n")
		}
	}
	return b.String()
}
