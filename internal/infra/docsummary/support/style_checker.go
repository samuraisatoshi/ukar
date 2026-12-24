// Package support holds two small adapters of the docsummary context: the STE style checker and the summary cache.
// It imports the docsummary domain, the shared STE lint and the standard library only.
package support

import (
	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// A report keeps at most maxExamples sentences. Each one has at most maxExampleRunes characters.
const (
	maxExamples     = 3
	maxExampleRunes = 160
)

// SteStyleChecker is the StyleChecker adapter over the shared STE lint.
// It is the only place of the context that knows the ste package (anti-corruption layer).
type SteStyleChecker struct{}

var _ ds.StyleChecker = (*SteStyleChecker)(nil)

// NewSteStyleChecker returns a checker. It has no state, so one value serves every caller.
func NewSteStyleChecker() *SteStyleChecker { return &SteStyleChecker{} }

// Check counts the sentences that break the rule. A sentence with two broken rules counts once.
// Examples holds the first sentences that break a rule, each cut to maxExampleRunes characters.
func (*SteStyleChecker) Check(text string) ds.StyleReport {
	rep := ste.Lint(text)
	counted := make(map[int]bool, len(rep.Violations))
	var out ds.StyleReport
	for _, v := range rep.Violations {
		if counted[v.Index] {
			continue
		}
		counted[v.Index] = true
		out.Violations++
		if len(out.Examples) < maxExamples {
			out.Examples = append(out.Examples, clip(rep.Sentences[v.Index].Text, maxExampleRunes))
		}
	}
	return out
}

// clip cuts s to at most n characters. It never cuts inside a multi-byte character.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
