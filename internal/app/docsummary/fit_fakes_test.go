package docsummary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const (
	fitRef       = "ref:file:docs/guide.md"
	fitModelName = "stub-model"
	fitNeedText  = "how the cache key is built"
)

// fitReply is one scripted answer of the stub model.
type fitReply struct {
	out string
	err error
}

// fitStubModel returns the scripted replies in order and records each request.
type fitStubModel struct {
	name    string
	replies []fitReply
	got     []ds.ModelRequest
}

func (m *fitStubModel) Name() string { return m.name }

func (m *fitStubModel) Generate(_ context.Context, req ds.ModelRequest) (string, error) {
	m.got = append(m.got, req)
	if len(m.got) > len(m.replies) {
		return "", errors.New("fit stub model: no scripted reply left")
	}
	r := m.replies[len(m.got)-1]
	return r.out, r.err
}

// fitRig is a handler over a stub model, with a default source of 12 lines.
type fitRig struct {
	h     *FitHandler
	model *fitStubModel
	src   ds.Source
}

func fitNewRig(t *testing.T, replies ...fitReply) *fitRig {
	t.Helper()
	model := &fitStubModel{name: fitModelName, replies: replies}
	h, err := NewFitHandler(model)
	if err != nil {
		t.Fatal(err)
	}
	return &fitRig{h: h, model: model, src: fitSource(t, fitRef, fitDoc(12))}
}

func (r *fitRig) handle() (ds.Summary, error) {
	return r.h.Handle(context.Background(), r.src, fitReq(fitNeedText))
}

func fitSource(t *testing.T, ref, text string) ds.Source {
	t.Helper()
	src, err := ds.NewSource(ref, "docs/guide.md", ds.KindMarkdown, text)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func fitReq(need string) Request {
	return Request{Target: "docs/guide.md", Type: ds.TypeFit, Need: need}
}

// fitDoc is a text of n lines, "line 1" to "line n", with a final newline.
func fitDoc(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// fitRefOfLen builds a source ref of exactly n characters.
func fitRefOfLen(n int) string { return "ref:file:" + strings.Repeat("a", n-12) + ".md" }

// fitChain builds n single digit ranges {1,2}, {2,3} and so on. Each ref adds 5 characters to the source ref.
func fitChain(n int) [][2]int {
	out := make([][2]int, n)
	for i := range out {
		out[i] = [2]int{i + 1, i + 2}
	}
	return out
}

// fitJSON builds the answer of the model: the verdict word and the ranges.
func fitJSON(verdict string, ranges ...[2]int) string {
	rs := make([]fitRange, len(ranges))
	for i, r := range ranges {
		rs[i] = fitRange{Start: r[0], End: r[1]}
	}
	raw, err := json.Marshal(fitAnswer{Verdict: verdict, Ranges: rs})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// fitOut is a reply with the given text.
func fitOut(out string) fitReply { return fitReply{out: out} }

// fitPairs lists the start and end of each range, so that a test can compare them.
func fitPairs(rs []ds.Range) [][2]int {
	out := make([][2]int, len(rs))
	for i, r := range rs {
		out[i] = [2]int{r.Start(), r.End()}
	}
	return out
}
