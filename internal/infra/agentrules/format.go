package agentrules

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
)

// WriteTable prints the report as text: the sizes, the duplicates, the conflicts, the overruns and the result.
func WriteTable(w io.Writer, r ds.Report) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "LAYER\tCHARS\tTOKENS\tLOADED")
	for _, s := range r.Sizes {
		loaded := "on demand"
		if s.Eager {
			loaded = "at start"
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%s\n", s.Name, s.Chars, s.Tokens, loaded)
	}
	fmt.Fprintf(tw, "TOTAL\t%d\t%d\t\n", r.TotalChars, r.TotalTokens)
	fmt.Fprintf(tw, "LOADED AT START\t%d\t%d\t\n", r.EagerChars, r.EagerTokens)
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("agentrules: write the sizes: %w", err)
	}
	fmt.Fprintf(w, "\nDUPLICATE SENTENCES: %d\n", len(r.Duplicates))
	for _, d := range r.Duplicates {
		fmt.Fprintf(w, "  %q in %s\n", d.Sentence, strings.Join(d.Layers, ", "))
	}
	fmt.Fprintf(w, "\nCONFLICTING VALUES: %d\n", len(r.Conflicts))
	for _, c := range r.Conflicts {
		parts := make([]string, 0, len(c.Values))
		for _, v := range c.Values {
			parts = append(parts, fmt.Sprintf("%s [%s]", v.Value, strings.Join(v.Layers, ", ")))
		}
		label := c.Rule
		if c.Expected != "" {
			label = fmt.Sprintf("%s (decided %s)", c.Rule, c.Expected)
		}
		fmt.Fprintf(w, "  %s: %s\n", label, strings.Join(parts, " | "))
	}
	fmt.Fprintf(w, "\nOVER BUDGET: %d\n", len(r.Overruns))
	for _, o := range r.Overruns {
		fmt.Fprintf(w, "  %s: %d tokens, the limit is %d\n", o.Layer, o.Tokens, o.Max)
	}
	result := "clean"
	if !r.Clean() {
		result = fmt.Sprintf("%d duplicates, %d conflicts and %d over budget", len(r.Duplicates), len(r.Conflicts), len(r.Overruns))
	}
	_, err := fmt.Fprintf(w, "\nRESULT: %s\n", result)
	return err
}

type layerJSON struct {
	Name   string `json:"name"`
	Chars  int    `json:"chars"`
	Tokens int    `json:"tokens"`
	Eager  bool   `json:"eager"`
}

type duplicateJSON struct {
	Sentence string   `json:"sentence"`
	Layers   []string `json:"layers"`
}

type valueJSON struct {
	Value  string   `json:"value"`
	Layers []string `json:"layers"`
}

type conflictJSON struct {
	Rule     string      `json:"rule"`
	Expected string      `json:"expected,omitempty"`
	Values   []valueJSON `json:"values"`
}

type overrunJSON struct {
	Layer  string `json:"layer"`
	Tokens int    `json:"tokens"`
	Max    int    `json:"max"`
}

type reportJSON struct {
	Layers      []layerJSON     `json:"layers"`
	TotalChars  int             `json:"total_chars"`
	TotalTokens int             `json:"total_tokens"`
	EagerChars  int             `json:"eager_chars"`
	EagerTokens int             `json:"eager_tokens"`
	Duplicates  []duplicateJSON `json:"duplicates"`
	Conflicts   []conflictJSON  `json:"conflicts"`
	Overruns    []overrunJSON   `json:"overruns"`
	Clean       bool            `json:"clean"`
}

// WriteJSON prints the report as one JSON document. The lists are never null.
func WriteJSON(w io.Writer, r ds.Report) error {
	out := reportJSON{
		Layers: []layerJSON{}, Duplicates: []duplicateJSON{}, Conflicts: []conflictJSON{}, Overruns: []overrunJSON{},
		TotalChars: r.TotalChars, TotalTokens: r.TotalTokens, EagerChars: r.EagerChars, EagerTokens: r.EagerTokens,
		Clean: r.Clean(),
	}
	for _, s := range r.Sizes {
		out.Layers = append(out.Layers, layerJSON{Name: s.Name, Chars: s.Chars, Tokens: s.Tokens, Eager: s.Eager})
	}
	for _, d := range r.Duplicates {
		out.Duplicates = append(out.Duplicates, duplicateJSON{Sentence: d.Sentence, Layers: d.Layers})
	}
	for _, c := range r.Conflicts {
		cj := conflictJSON{Rule: c.Rule, Expected: c.Expected, Values: []valueJSON{}}
		for _, v := range c.Values {
			cj.Values = append(cj.Values, valueJSON{Value: v.Value, Layers: v.Layers})
		}
		out.Conflicts = append(out.Conflicts, cj)
	}
	for _, o := range r.Overruns {
		out.Overruns = append(out.Overruns, overrunJSON{Layer: o.Layer, Tokens: o.Tokens, Max: o.Max})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return fmt.Errorf("agentrules: write the JSON report: %w", err)
	}
	return nil
}
