package docsummary

import "strings"

// TriageNotice is the fixed text that every summary carries.
const TriageNotice = "triage only: read the source before you act"

// Overview limits: 3 to 5 sentences and one separate line on when to read the document.
const (
	MinOverviewSentences = 3
	MaxOverviewSentences = 5
)

// Meta is where a summary comes from: the source, and for a model type the model and the prompt.
type Meta struct {
	SourceRef     string
	SourceHash    SourceHash
	Model         string
	PromptVersion string
}

func (m Meta) validate(usesModel bool) error {
	if strings.TrimSpace(m.SourceRef) == "" {
		return invalid("source ref is empty")
	}
	if m.SourceHash == (SourceHash{}) {
		return invalid("source hash is empty")
	}
	if usesModel {
		if strings.TrimSpace(m.Model) == "" {
			return invalid("model is empty")
		}
		if strings.TrimSpace(m.PromptVersion) == "" {
			return invalid("prompt version is empty")
		}
		return nil
	}
	if m.Model != "" || m.PromptVersion != "" {
		return invalid("a type with no model carries no model and no prompt version")
	}
	return nil
}

// Style is the result of the STE check: ok, or the number of sentences that break the rule.
type Style struct {
	OK         bool
	Violations int
}

func (s Style) validate() error {
	switch {
	case s.Violations < 0:
		return invalid("style violations are negative: %d", s.Violations)
	case s.OK && s.Violations != 0:
		return invalid("style is ok with %d violations", s.Violations)
	case !s.OK && s.Violations == 0:
		return invalid("style is not ok with 0 violations")
	}
	return nil
}

// Grounding is the result of the grounding check: ok, or the items that the source lacks.
type Grounding struct {
	OK      bool
	Missing []string
}

func (g Grounding) validate() error {
	if g.OK != (len(g.Missing) == 0) {
		return invalid("grounding ok is %v with %d missing items", g.OK, len(g.Missing))
	}
	return nil
}

// Summary is the immutable result of doc_summarize and the aggregate root of the context.
// Build it with NewOverview, NewSections or NewFit; each constructor checks its invariants.
type Summary struct {
	typ        SummaryType
	meta       Meta
	sentences  []string
	whenToRead string
	sections   []Section
	need       Need
	verdict    Verdict
	reads      []Range
	style      Style
	grounding  Grounding
	omitted    int
}

// NewOverview builds an overview: 3 to 5 sentences and one line on when to read the document.
func NewOverview(meta Meta, sentences []string, whenToRead string, style Style, grounding Grounding) (Summary, error) {
	if err := checkModelResult(meta, style, grounding); err != nil {
		return Summary{}, err
	}
	if n := len(sentences); n < MinOverviewSentences || n > MaxOverviewSentences {
		return Summary{}, invalid("an overview has %d sentences, it needs %d to %d", n, MinOverviewSentences, MaxOverviewSentences)
	}
	for i, s := range sentences {
		if strings.TrimSpace(s) == "" {
			return Summary{}, invalid("overview sentence %d is empty", i+1)
		}
	}
	if strings.TrimSpace(whenToRead) == "" {
		return Summary{}, invalid("overview line on when to read is empty")
	}
	return Summary{
		typ: TypeOverview, meta: meta, sentences: append([]string(nil), sentences...),
		whenToRead: strings.TrimSpace(whenToRead), style: style, grounding: copyGrounding(grounding),
	}, nil
}

// NewSections builds the sections answer. It needs no model, so it carries no model and no prompt version.
func NewSections(meta Meta, sections []Section) (Summary, error) {
	if err := meta.validate(false); err != nil {
		return Summary{}, err
	}
	for i, s := range sections {
		if s == (Section{}) {
			return Summary{}, invalid("section %d is empty", i+1)
		}
	}
	return Summary{typ: TypeSections, meta: meta, sections: append([]Section(nil), sections...)}, nil
}

// NewFit builds the fit answer. A yes or a partial verdict names at least one range to read; a no names none.
func NewFit(meta Meta, need Need, verdict Verdict, reads []Range, style Style, grounding Grounding) (Summary, error) {
	if err := checkModelResult(meta, style, grounding); err != nil {
		return Summary{}, err
	}
	if need == (Need{}) {
		return Summary{}, invalid("fit needs a need")
	}
	if _, err := ParseVerdict(string(verdict)); err != nil {
		return Summary{}, err
	}
	switch {
	case verdict == VerdictNo && len(reads) != 0:
		return Summary{}, invalid("a no verdict names no range, got %d", len(reads))
	case verdict != VerdictNo && len(reads) == 0:
		return Summary{}, invalid("a %s verdict names at least one range", verdict)
	}
	return Summary{
		typ: TypeFit, meta: meta, need: need, verdict: verdict, reads: append([]Range(nil), reads...),
		style: style, grounding: copyGrounding(grounding),
	}, nil
}

func checkModelResult(meta Meta, style Style, grounding Grounding) error {
	if err := meta.validate(true); err != nil {
		return err
	}
	if err := style.validate(); err != nil {
		return err
	}
	return grounding.validate()
}

func copyGrounding(g Grounding) Grounding {
	return Grounding{OK: g.OK, Missing: append([]string{}, g.Missing...)}
}

// WithOmitted returns a copy of an answer that says how many items its token cap cut.
// The items are sections, overview sentences or fit ranges, so it works for the three types.
func (s Summary) WithOmitted(n int) (Summary, error) {
	if s.typ == "" {
		return Summary{}, invalid("a summary with no type cannot carry an omitted count")
	}
	if n < 0 {
		return Summary{}, invalid("omitted items are negative: %d", n)
	}
	s.omitted = n
	return s, nil
}

// Omitted is the number of items that the token cap cut from the answer.
func (s Summary) Omitted() int { return s.omitted }

func (s Summary) Type() SummaryType  { return s.typ }
func (s Summary) Meta() Meta         { return s.meta }
func (s Summary) WhenToRead() string { return s.whenToRead }
func (s Summary) Need() Need         { return s.need }
func (s Summary) Verdict() Verdict   { return s.verdict }
func (s Summary) Style() Style       { return s.style }

// Sentences returns a copy of the overview sentences.
func (s Summary) Sentences() []string { return append([]string(nil), s.sentences...) }

// Sections returns a copy of the sections.
func (s Summary) Sections() []Section { return append([]Section(nil), s.sections...) }

// Reads returns a copy of the ranges that a fit answer asks to read.
func (s Summary) Reads() []Range { return append([]Range(nil), s.reads...) }

// Grounding returns a copy of the grounding result.
func (s Summary) Grounding() Grounding { return copyGrounding(s.grounding) }
