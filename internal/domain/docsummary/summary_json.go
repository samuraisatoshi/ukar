package docsummary

import "encoding/json"

// The wire shape of each type. The field order is part of the contract (golden tests).
// Every range comes with its ref, so an agent can open it with ref_read.
// The omitted field appears only when a token cap cut items: sections, sentences or ranges.

type styleJSON struct {
	OK         bool `json:"ok"`
	Violations int  `json:"violations"`
}

type groundedJSON struct {
	OK      bool     `json:"ok"`
	Missing []string `json:"missing"`
}

type sectionRefJSON struct {
	Title string `json:"title"`
	Range Range  `json:"range"`
	Ref   string `json:"ref"`
}

type readRefJSON struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Ref   string `json:"ref"`
}

type overviewJSON struct {
	Type          SummaryType  `json:"type"`
	SourceRef     string       `json:"source_ref"`
	SourceHash    SourceHash   `json:"source_hash"`
	Model         string       `json:"model"`
	PromptVersion string       `json:"prompt_version"`
	Text          []string     `json:"text"`
	WhenToRead    string       `json:"when_to_read"`
	Ste           styleJSON    `json:"ste"`
	Grounded      groundedJSON `json:"grounded"`
	Omitted       int          `json:"omitted,omitempty"`
	Notice        string       `json:"notice"`
}

type sectionsJSON struct {
	Type       SummaryType      `json:"type"`
	SourceRef  string           `json:"source_ref"`
	SourceHash SourceHash       `json:"source_hash"`
	Sections   []sectionRefJSON `json:"sections"`
	Omitted    int              `json:"omitted,omitempty"`
	Notice     string           `json:"notice"`
}

type fitJSON struct {
	Type          SummaryType   `json:"type"`
	SourceRef     string        `json:"source_ref"`
	SourceHash    SourceHash    `json:"source_hash"`
	Model         string        `json:"model"`
	PromptVersion string        `json:"prompt_version"`
	Need          string        `json:"need"`
	Verdict       Verdict       `json:"verdict"`
	Read          []readRefJSON `json:"read"`
	Ste           styleJSON     `json:"ste"`
	Grounded      groundedJSON  `json:"grounded"`
	Omitted       int           `json:"omitted,omitempty"`
	Notice        string        `json:"notice"`
}

// MarshalJSON writes the shape of the type of the summary. A zero Summary is an error.
func (s Summary) MarshalJSON() ([]byte, error) {
	g := s.Grounding()
	st := styleJSON{OK: s.style.OK, Violations: s.style.Violations}
	switch s.typ {
	case TypeOverview:
		return json.Marshal(overviewJSON{
			Type: s.typ, SourceRef: s.meta.SourceRef, SourceHash: s.meta.SourceHash, Model: s.meta.Model, PromptVersion: s.meta.PromptVersion,
			Text: s.Sentences(), WhenToRead: s.whenToRead, Ste: st, Grounded: groundedJSON{OK: g.OK, Missing: g.Missing}, Omitted: s.omitted, Notice: TriageNotice,
		})
	case TypeSections:
		return json.Marshal(sectionsJSON{
			Type: s.typ, SourceRef: s.meta.SourceRef, SourceHash: s.meta.SourceHash, Sections: s.sectionRefs(), Omitted: s.omitted, Notice: TriageNotice,
		})
	case TypeFit:
		return json.Marshal(fitJSON{
			Type: s.typ, SourceRef: s.meta.SourceRef, SourceHash: s.meta.SourceHash, Model: s.meta.Model, PromptVersion: s.meta.PromptVersion,
			Need: s.need.String(), Verdict: s.verdict, Read: s.readRefs(), Ste: st, Grounded: groundedJSON{OK: g.OK, Missing: g.Missing}, Omitted: s.omitted, Notice: TriageNotice,
		})
	}
	return nil, invalid("a summary with no type cannot be written")
}

func (s Summary) sectionRefs() []sectionRefJSON {
	out := make([]sectionRefJSON, 0, len(s.sections))
	for _, sec := range s.sections {
		out = append(out, sectionRefJSON{Title: sec.title, Range: sec.rng, Ref: sec.rng.RefIn(s.meta.SourceRef)})
	}
	return out
}

func (s Summary) readRefs() []readRefJSON {
	out := make([]readRefJSON, 0, len(s.reads))
	for _, r := range s.reads {
		out = append(out, readRefJSON{Start: r.start, End: r.end, Ref: r.RefIn(s.meta.SourceRef)})
	}
	return out
}
