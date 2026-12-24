// Package memoryindex holds the use cases that audit the memory index and rebuild it from the topic files.
// It imports the standard library and the memoryindex domain only.
package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// Plan is a proposed index and its measures. Nothing is written by a plan.
// Options are the options that rendered the text, with the hook length that the fit chose. Runway is the number of memories
// that can still be added while the hooks stay at ds.RunwayHookChars or more, under the fit target.
type Plan struct {
	Text     string
	Entries  []ds.Entry
	Lines    int
	Chars    int
	Tokens   int
	Overruns []ds.Overrun
	Options  ds.Options
	Runway   int
}

// Shape is the shape of the lines of the plan. An empty shape in the options is plain.
func (p Plan) Shape() ds.Shape {
	if p.Options.Shape == ds.ShapeLink {
		return ds.ShapeLink
	}
	return ds.ShapePlain
}

// WithinBudget reports that the plan breaks no limit.
func (p Plan) WithinBudget() bool { return len(p.Overruns) == 0 }

// Retrieval is the result of the retrieval check: the share of entries that the index lines find again.
type Retrieval struct {
	Top3    float64
	Checked int
	Skipped int
}

// Rebuilder plans the index from the topic files.
type Rebuilder struct {
	source ds.EntrySource
	opts   ds.Options
	budget ds.Budget
}

// NewRebuilder returns a rebuilder. A nil source is an error.
func NewRebuilder(source ds.EntrySource, opts ds.Options, budget ds.Budget) (*Rebuilder, error) {
	if source == nil {
		return nil, fmt.Errorf("%w: the rebuilder needs an entry source", ds.ErrInvalid)
	}
	return &Rebuilder{source: source, opts: opts, budget: budget}, nil
}

// Plan reads the topic files and renders the index. It reads and writes nothing else.
func (r *Rebuilder) Plan(ctx context.Context) (Plan, error) {
	entries, err := r.source.Entries(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("memoryindex: read the topic files: %w", err)
	}
	if len(entries) == 0 {
		return Plan{}, errors.New("memoryindex: the source gave no topic file")
	}
	// The fit aims at a share of the token limit, so that room for growth remains. The budget gate keeps the full limit.
	o, target := r.opts, ds.FitTarget(r.budget.MaxTokens)
	if o.FitMax > 0 {
		o.HookChars = ds.Fit(entries, o, target, o.FitMax).HookChars
	}
	text := ds.Render(entries, o)
	return Plan{
		Text: text, Entries: entries, Lines: strings.Count(text, "\n"), Chars: len([]rune(text)),
		Tokens: ds.Tokens(text), Overruns: ds.CheckBudget(text, r.budget),
		Options: o, Runway: ds.Runway(entries, o, target),
	}, nil
}

// Verify embeds the opening of each memory and its index line, and measures how often the line finds its memory again.
// An entry with no opening is skipped and counted. A failure of the model wraps ds.ErrModelFailed.
func (r *Rebuilder) Verify(ctx context.Context, p Plan, e ds.Embedder) (Retrieval, error) {
	if e == nil {
		return Retrieval{}, fmt.Errorf("%w: the check needs an embedder", ds.ErrInvalid)
	}
	var lines, queries []string
	skipped := 0
	for _, en := range p.Entries {
		if strings.TrimSpace(en.Opening()) == "" {
			skipped++
			continue
		}
		lines = append(lines, en.LineFor(p.Options))
		queries = append(queries, en.Opening())
	}
	if len(lines) == 0 {
		return Retrieval{}, errors.New("memoryindex: no entry has an opening, so the retrieval check cannot run")
	}
	lineVecs, err := e.Embed(ctx, lines)
	if err != nil {
		return Retrieval{}, fmt.Errorf("%w: embed the index lines: %w", ds.ErrModelFailed, err)
	}
	queryVecs, err := e.Embed(ctx, queries)
	if err != nil {
		return Retrieval{}, fmt.Errorf("%w: embed the openings: %w", ds.ErrModelFailed, err)
	}
	rate, err := ds.Top3Rate(queryVecs, lineVecs)
	if err != nil {
		return Retrieval{}, fmt.Errorf("%w: %w", ds.ErrModelFailed, err)
	}
	return Retrieval{Top3: rate, Checked: len(lines), Skipped: skipped}, nil
}
