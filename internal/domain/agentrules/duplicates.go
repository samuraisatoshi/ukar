package agentrules

import "sort"

// Duplicate is a normalized sentence that appears in two or more layers.
type Duplicate struct {
	Sentence string
	Layers   []string
}

// FindDuplicates returns the sentences that appear in at least two layers, sorted by sentence.
// A sentence that repeats inside one layer is not a duplicate.
func FindDuplicates(layers []Layer) []Duplicate {
	where := map[string][]string{}
	for _, l := range layers {
		seen := map[string]bool{}
		for _, s := range Sentences(l.Text()) {
			if !seen[s] {
				seen[s] = true
				where[s] = append(where[s], l.Name())
			}
		}
	}
	var out []Duplicate
	for s, names := range where {
		if len(names) > 1 {
			out = append(out, Duplicate{Sentence: s, Layers: names})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sentence < out[j].Sentence })
	return out
}
