package agentrules

import "context"

// LayerSource gives the layers to audit.
type LayerSource interface {
	Layers(ctx context.Context) ([]Layer, error)
}

// LayerSize is the size of one layer.
type LayerSize struct {
	Name   string
	Chars  int
	Tokens int
	Eager  bool
}

// Report is the result of an audit. The eager totals count the layers that load at each session start.
type Report struct {
	Sizes       []LayerSize
	TotalChars  int
	TotalTokens int
	EagerChars  int
	EagerTokens int
	Duplicates  []Duplicate
	Conflicts   []Conflict
	Overruns    []Overrun
}

// Clean reports that the audit found no duplicate, no conflict and no layer over its budget.
func (r Report) Clean() bool {
	return len(r.Duplicates) == 0 && len(r.Conflicts) == 0 && len(r.Overruns) == 0
}

// Audit measures the layers, and looks for repeated sentences, conflicting values and layers over the budget.
func Audit(layers []Layer, rules []ValueRule, budget Budget) Report {
	rep := Report{Duplicates: FindDuplicates(layers), Conflicts: FindConflicts(layers, rules), Overruns: FindOverruns(layers, budget)}
	for _, l := range layers {
		rep.Sizes = append(rep.Sizes, LayerSize{Name: l.Name(), Chars: l.Chars(), Tokens: l.Tokens(), Eager: l.Eager()})
		rep.TotalChars += l.Chars()
		rep.TotalTokens += l.Tokens()
		if l.Eager() {
			rep.EagerChars += l.Chars()
			rep.EagerTokens += l.Tokens()
		}
	}
	return rep
}
