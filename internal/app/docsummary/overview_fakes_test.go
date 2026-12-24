package docsummary

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const overviewRef = "ref:file:docs/guide.md"

const overviewModelName = "stub-model"

// overviewText holds no item that the grounding check looks at.
const overviewText = "The tool reads a config file and writes a report.\nIt keeps one log for each run.\n"

// overviewWhen is the when-to-read line of the stub answers. It has 33 characters.
const overviewWhen = "Read it when you edit the config."

// overviewClean is a valid answer: 3 sentences with a final period and no item to ground.
var overviewClean = []string{
	"The tool reads a config file.",
	"It writes a report for each run.",
	"It keeps one log for each run.",
}

// overviewReply is one scripted answer of the stub model.
type overviewReply struct {
	out string
	err error
}

// overviewStubModel returns the scripted replies in order and records each request.
type overviewStubModel struct {
	name    string
	replies []overviewReply
	got     []ds.ModelRequest
}

func (m *overviewStubModel) Name() string { return m.name }

func (m *overviewStubModel) Generate(_ context.Context, req ds.ModelRequest) (string, error) {
	m.got = append(m.got, req)
	if len(m.got) > len(m.replies) {
		return "", errors.New("overview stub model: no scripted reply left")
	}
	r := m.replies[len(m.got)-1]
	return r.out, r.err
}

// overviewStubStyle returns the scripted reports in order. After the last report it says ok.
type overviewStubStyle struct {
	reports []ds.StyleReport
	texts   []string
}

func (s *overviewStubStyle) Check(text string) ds.StyleReport {
	s.texts = append(s.texts, text)
	if len(s.texts) > len(s.reports) {
		return ds.StyleReport{}
	}
	return s.reports[len(s.texts)-1]
}

// overviewRig is a handler over a stub model and a stub style checker, with a default source.
type overviewRig struct {
	h     *OverviewHandler
	model *overviewStubModel
	style *overviewStubStyle
	src   ds.Source
}

func overviewNewRig(t *testing.T, reports []ds.StyleReport, replies ...overviewReply) *overviewRig {
	t.Helper()
	model := &overviewStubModel{name: overviewModelName, replies: replies}
	style := &overviewStubStyle{reports: reports}
	h, err := NewOverviewHandler(model, style)
	if err != nil {
		t.Fatal(err)
	}
	return &overviewRig{h: h, model: model, style: style, src: overviewSource(t, overviewText)}
}

func (r *overviewRig) handle() (ds.Summary, error) {
	return r.h.Handle(context.Background(), r.src, overviewReq())
}

func overviewSource(t *testing.T, text string) ds.Source {
	t.Helper()
	src, err := ds.NewSource(overviewRef, "docs/guide.md", ds.KindMarkdown, text)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func overviewReq() Request {
	return Request{Target: "docs/guide.md", Type: ds.TypeOverview}
}

// overviewJSON builds the answer of the model: the sentences and the fixed when-to-read line.
func overviewJSON(sentences ...string) string {
	raw, err := json.Marshal(overviewAnswer{Sentences: sentences, WhenToRead: overviewWhen})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// overviewOK is a reply with the clean answer.
func overviewOK() overviewReply { return overviewReply{out: overviewJSON(overviewClean...)} }

// overviewSentence builds a sentence of n characters: n-1 copies of ch and a final period.
func overviewSentence(n int, ch string) string { return strings.Repeat(ch, n-1) + "." }

// overviewLong is 5 sentences of 150 characters. Only the first 3 fit in the token cap.
func overviewLong() []string {
	return []string{
		overviewSentence(150, "a"), overviewSentence(150, "b"), overviewSentence(150, "c"),
		overviewSentence(150, "d"), overviewSentence(150, "e"),
	}
}

// overviewViolation is a style report with n violations and the given example sentences.
func overviewViolation(n int, examples ...string) ds.StyleReport {
	return ds.StyleReport{Violations: n, Examples: examples}
}
