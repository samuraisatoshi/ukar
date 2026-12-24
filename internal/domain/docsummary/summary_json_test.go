package docsummary

import (
	"encoding/json"
	"strings"
	"testing"
)

// Golden tests: the field names and their order are part of the wire contract of doc_summarize.
// Every range carries its ref, so an agent can open it with ref_read.

const (
	abcHash = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	goldRef = "ref:file:docs/cache.md"
	notice  = `"notice":"triage only: read the source before you act"`
)

func golden(t *testing.T, s Summary, want string) {
	t.Helper()
	got, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("JSON changed.\n got: %s\nwant: %s", got, want)
	}
}

func goldMeta(t *testing.T, model, prompt string) Meta {
	t.Helper()
	h, err := NewSourceHash(abcHash)
	if err != nil {
		t.Fatal(err)
	}
	return Meta{SourceRef: goldRef, SourceHash: h, Model: model, PromptVersion: prompt}
}

func TestGoldenOverview(t *testing.T) {
	s, err := NewOverview(goldMeta(t, "gemma4:12b-mlx", "v1"),
		[]string{"The guide explains the cache.", "It lists the keys.", "It names the limits."}, "Read it when you tune the cache.",
		Style{OK: true}, Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, s, `{"type":"overview","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","model":"gemma4:12b-mlx","prompt_version":"v1",`+
		`"text":["The guide explains the cache.","It lists the keys.","It names the limits."],"when_to_read":"Read it when you tune the cache.",`+
		`"ste":{"ok":true,"violations":0},"grounded":{"ok":true,"missing":[]},`+notice+`}`)
}

func TestGoldenOverviewWithFlags(t *testing.T) {
	s, err := NewOverview(goldMeta(t, "m", "v1"), []string{"a", "b", "c"}, "w",
		Style{Violations: 2}, Grounding{Missing: []string{"foo_bar", "CD-9"}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, s, `{"type":"overview","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","model":"m","prompt_version":"v1","text":["a","b","c"],"when_to_read":"w",`+
		`"ste":{"ok":false,"violations":2},"grounded":{"ok":false,"missing":["foo_bar","CD-9"]},`+notice+`}`)
}

func TestGoldenSections(t *testing.T) {
	a, _ := NewSection("Intro", mustRange(t, 1, 9))
	b, _ := NewSection("Limits", mustRange(t, 10, 20))
	s, err := NewSections(goldMeta(t, "", ""), []Section{a, b})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, s, `{"type":"sections","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","sections":[`+
		`{"title":"Intro","range":{"start":1,"end":9},"ref":"`+goldRef+`#L1-9"},`+
		`{"title":"Limits","range":{"start":10,"end":20},"ref":"`+goldRef+`#L10-20"}],`+notice+`}`)

	empty, _ := NewSections(goldMeta(t, "", ""), nil)
	golden(t, empty, `{"type":"sections","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","sections":[],`+notice+`}`)
}

// Omitted sections are named in the answer, and only when there are some.
func TestGoldenSectionsOmitted(t *testing.T) {
	a, _ := NewSection("Intro", mustRange(t, 1, 9))
	s, _ := NewSections(goldMeta(t, "", ""), []Section{a})
	o, err := s.WithOmitted(12)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, o, `{"type":"sections","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","sections":[`+
		`{"title":"Intro","range":{"start":1,"end":9},"ref":"`+goldRef+`#L1-9"}],"omitted":12,`+notice+`}`)
}

func TestGoldenFit(t *testing.T) {
	need, _ := NewNeed("find the cache rules")
	s, err := NewFit(goldMeta(t, "gemma4:12b-mlx", "v1"), need, VerdictPartial,
		[]Range{mustRange(t, 3, 12)}, Style{OK: true}, Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, s, `{"type":"fit","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","model":"gemma4:12b-mlx","prompt_version":"v1","need":"find the cache rules",`+
		`"verdict":"partial","read":[{"start":3,"end":12,"ref":"`+goldRef+`#L3-12"}],"ste":{"ok":true,"violations":0},"grounded":{"ok":true,"missing":[]},`+notice+`}`)

	no, _ := NewFit(goldMeta(t, "m", "v1"), need, VerdictNo, nil, Style{OK: true}, Grounding{OK: true})
	got, _ := json.Marshal(no)
	if want := `"verdict":"no","read":[]`; !strings.Contains(string(got), want) {
		t.Fatalf("a no verdict writes an empty read list, got %s", got)
	}
}
