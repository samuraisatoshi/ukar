package gosections_test

import (
	"errors"
	"fmt"
	"go/scanner"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/infra/docsummary/gosections"
)

type want struct {
	title      string
	start, end int
}

// lines joins the arguments as the lines of a source: the line number is the argument position.
func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

func summarize(secs []docsummary.Section) []want {
	out := make([]want, 0, len(secs))
	for _, s := range secs {
		out = append(out, want{s.Title(), s.Range().Start(), s.Range().End()})
	}
	return out
}

func TestExtractTable(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{
			name: "package clause only",
			src:  lines("package alpha"),
			want: []want{{"package alpha", 1, 1}},
		},
		{
			name: "plain function and one import",
			src: lines(
				"package app",
				"",
				`import "fmt"`,
				"",
				"func Hello() {",
				"\tfmt.Println(\"hello\")",
				"}",
			),
			want: []want{{"package app", 1, 1}, {"func Hello", 5, 7}},
		},
		{
			name: "import block gives no section",
			src: lines(
				"package app",
				"",
				"import (",
				"\t\"fmt\"",
				"\t\"os\"",
				")",
				"",
				"func Main() {",
				"}",
			),
			want: []want{{"package app", 1, 1}, {"func Main", 8, 9}},
		},
		{
			name: "method with a pointer receiver",
			src: lines(
				"package store",
				"",
				"type Reader struct{}",
				"",
				"func (r *Reader) Read() error {",
				"\treturn nil",
				"}",
			),
			want: []want{{"package store", 1, 1}, {"type Reader", 3, 3}, {"func (*Reader) Read", 5, 7}},
		},
		{
			name: "methods with a value receiver, named and unnamed",
			src: lines(
				"package store",
				"",
				"type Reader struct{}",
				"",
				"func (r Reader) Name() string {",
				"\treturn \"reader\"",
				"}",
				"",
				"func (Reader) Size() int {",
				"\treturn 0",
				"}",
			),
			want: []want{
				{"package store", 1, 1}, {"type Reader", 3, 3},
				{"func (Reader) Name", 5, 7}, {"func (Reader) Size", 9, 11},
			},
		},
		{
			name: "generic function, generic types and generic receivers",
			src: lines(
				"package gen",
				"",
				"func Map[T, U any](xs []T, f func(T) U) []U {",
				"\tout := make([]U, 0, len(xs))",
				"\tfor _, x := range xs {",
				"\t\tout = append(out, f(x))",
				"\t}",
				"\treturn out",
				"}",
				"",
				"type Stack[T any] struct {",
				"\titems []T",
				"}",
				"",
				"func (s *Stack[T]) Push(x T) {",
				"\ts.items = append(s.items, x)",
				"}",
				"",
				"type Pair[K comparable, V any] struct {",
				"\tkey K",
				"\tval V",
				"}",
				"",
				"func (p Pair[K, V]) Key() K {",
				"\treturn p.key",
				"}",
			),
			want: []want{
				{"package gen", 1, 1}, {"func Map", 3, 9},
				{"type Stack", 11, 13}, {"func (*Stack) Push", 15, 17},
				{"type Pair", 19, 22}, {"func (Pair) Key", 24, 26},
			},
		},
		{
			name: "struct, interface and alias types",
			src: lines(
				"package shapes",
				"",
				"type Config struct {",
				"\tName string",
				"\tSize int",
				"}",
				"",
				"type Store interface {",
				"\tGet(key string) (string, error)",
				"\tPut(key, value string) error",
				"}",
				"",
				"type ID = string",
			),
			want: []want{
				{"package shapes", 1, 1}, {"type Config", 3, 6},
				{"type Store", 8, 11}, {"type ID", 13, 13},
			},
		},
		{
			name: "const group and var group with several names",
			src: lines(
				"package modes",
				"",
				"const (",
				"\tModeRead = iota",
				"\tModeWrite",
				"\tModeAppend",
				")",
				"",
				"var (",
				"\tErrOne = errors.New(\"one\")",
				"\tErrTwo = errors.New(\"two\")",
				"\t_      = ErrOne",
				")",
			),
			want: []want{
				{"package modes", 1, 1},
				{"const (ModeRead, ModeWrite, ModeAppend)", 3, 7},
				{"var (ErrOne, ErrTwo, _)", 9, 13},
			},
		},
		{
			name: "single const and var, also with two names and a multi-line value",
			src: lines(
				"package vals",
				"",
				`const Version = "1.0"`,
				"",
				"var counter int",
				"",
				"var left, right = 1, 2",
				"",
				"var table = map[string]int{",
				"\t\"a\": 1,",
				"}",
			),
			want: []want{
				{"package vals", 1, 1}, {"const Version", 3, 3}, {"var counter", 5, 5},
				{"var left, right", 7, 7}, {"var table", 9, 11},
			},
		},
		{
			name: "a type group gives one section",
			src: lines(
				"package kinds",
				"",
				"type (",
				"\tA int",
				"\tB struct{}",
				"\tC interface{}",
				")",
			),
			want: []want{{"package kinds", 1, 1}, {"type (A, B, C)", 3, 7}},
		},
		{
			name: "a group with one spec keeps the group form",
			src: lines(
				"package one",
				"",
				"type (",
				"\tOnly int",
				")",
				"",
				"const (",
				"\tOnlyConst = 1",
				")",
			),
			want: []want{{"package one", 1, 1}, {"type (Only)", 3, 5}, {"const (OnlyConst)", 7, 9}},
		},
		{
			name: "doc comments do not move the start line",
			src: lines(
				"// Package doc describes the thing.",
				"// It has two lines.",
				"package doc",
				"",
				"// Run does the work.",
				"// It has a long comment.",
				"//",
				"// More text.",
				"func Run() {",
				"}",
				"",
				"/* Block comment for Thing. */",
				"type Thing struct {",
				"\tA int // trailing",
				"}",
				"",
				"// Limits of things.",
				"const (",
				"\tLow  = 1",
				"\tHigh = 2",
				")",
			),
			want: []want{
				{"package doc", 3, 3}, {"func Run", 9, 10},
				{"type Thing", 13, 15}, {"const (Low, High)", 18, 21},
			},
		},
		{
			name: "two functions",
			src: lines(
				"package pair",
				"",
				"func First() int {",
				"\treturn 1",
				"}",
				"",
				"func Second() int {",
				"\tx := 2",
				"\treturn x",
				"}",
			),
			want: []want{{"package pair", 1, 1}, {"func First", 3, 5}, {"func Second", 7, 10}},
		},
		{
			name: "one-line function and function without a body",
			src: lines(
				"package ext",
				"",
				"func One() int { return 1 }",
				"",
				"func external(x int) int",
			),
			want: []want{{"package ext", 1, 1}, {"func One", 3, 3}, {"func external", 5, 5}},
		},
		{
			name: "signature over several lines",
			src: lines(
				"package sig",
				"",
				"func Long(",
				"\ta int,",
				"\tb int,",
				") int {",
				"\treturn a + b",
				"}",
			),
			want: []want{{"package sig", 1, 1}, {"func Long", 3, 8}},
		},
		{
			name: "raw string over two lines",
			src: lines(
				"package raw",
				"",
				"var tmpl = `line one",
				"line two`",
				"",
				"func After() {}",
			),
			want: []want{{"package raw", 1, 1}, {"var tmpl", 3, 4}, {"func After", 6, 6}},
		},
		{
			name: "a line directive does not move the range",
			src: lines(
				"package ld",
				"",
				"//line other.go:100",
				"func Moved() {",
				"}",
			),
			want: []want{{"package ld", 1, 1}, {"func Moved", 4, 5}},
		},
		{
			name: "CRLF line endings",
			src: strings.ReplaceAll(lines(
				"package crlf", "", "func A() {", "}", "", "func B() {", "}",
			), "\n", "\r\n"),
			want: []want{{"package crlf", 1, 1}, {"func A", 3, 4}, {"func B", 6, 7}},
		},
		{
			name: "several init functions keep source order",
			src:  lines("package boot", "", "func init() {}", "", "func init() {}"),
			want: []want{{"package boot", 1, 1}, {"func init", 3, 3}, {"func init", 5, 5}},
		},
	}
	if len(cases) < 8 {
		t.Fatalf("the table has %d cases, want at least 8", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := gosections.Extractor{}.Extract(tc.src)
			if err != nil {
				t.Fatalf("Extract returned an error: %v", err)
			}
			if g := summarize(got); !slices.Equal(g, tc.want) {
				t.Fatalf("sections differ\n got: %v\nwant: %v", g, tc.want)
			}
		})
	}
}

func TestExtractCutsALongGroupTitle(t *testing.T) {
	ls := []string{"package big", "", "const ("}
	for i := 0; i < 60; i++ {
		ls = append(ls, fmt.Sprintf("\tOptionNumber%02d = %d", i, i))
	}
	ls = append(ls, ")")
	got, err := gosections.Extractor{}.Extract(lines(ls...))
	if err != nil {
		t.Fatalf("Extract returned an error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sections, want 2", len(got))
	}
	title, rng := got[1].Title(), got[1].Range()
	n := len([]rune(title))
	if n > docsummary.MaxTitleRunes || n < docsummary.MaxTitleRunes-20 {
		t.Errorf("title has %d characters, want from %d to %d: %q", n, docsummary.MaxTitleRunes-20, docsummary.MaxTitleRunes, title)
	}
	if !strings.HasPrefix(title, "const (OptionNumber00, OptionNumber01, ") || !strings.HasSuffix(title, ", ...)") {
		t.Errorf("title does not start with the first names or end with \", ...)\": %q", title)
	}
	if rng.Start() != 3 || rng.End() != 64 {
		t.Errorf("range is %d-%d, want 3-64", rng.Start(), rng.End())
	}
}

func TestExtractRejectsBrokenSource(t *testing.T) {
	cases := []struct {
		name string
		src  string
		part string
	}{
		{"empty text", "", "parse Go source"},
		{"prose", "this is not Go source\n", "parse Go source"},
		{"missing package clause", lines("func F() {", "}"), "parse Go source"},
		{"unclosed function", lines("package a", "", "func F() {"), "parse Go source"},
		{"receiver of a form that is not a type name", lines("package a", "", "func (x pkg.T) F() {", "}"), "receiver"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := gosections.Extractor{}.Extract(tc.src)
			if err == nil {
				t.Fatalf("Extract returned no error and the sections %v", summarize(got))
			}
			if got != nil {
				t.Errorf("got %v with an error, want nil", summarize(got))
			}
			if !strings.Contains(err.Error(), "gosections") || !strings.Contains(err.Error(), tc.part) {
				t.Errorf("error %q must name gosections and %q", err, tc.part)
			}
		})
	}
}

func TestExtractParseErrorKeepsTheCause(t *testing.T) {
	_, err := gosections.Extractor{}.Extract(lines("package a", "", "func F() {"))
	var list scanner.ErrorList
	if !errors.As(err, &list) {
		t.Fatalf("error %v does not wrap the parser error list", err)
	}
}

func TestSupports(t *testing.T) {
	var port docsummary.SectionExtractor = gosections.Extractor{}
	cases := []struct {
		kind docsummary.SourceKind
		want bool
	}{
		{docsummary.KindGo, true},
		{docsummary.KindMarkdown, false},
		{docsummary.KindText, false},
		{"", false},
		{"GO", false},
	}
	for _, tc := range cases {
		if got := port.Supports(tc.kind); got != tc.want {
			t.Errorf("Supports(%q) = %v, want %v", tc.kind, got, tc.want)
		}
	}
}

// symbolOf returns the symbol of a title, or the first name of a group, and whether it is a group.
func symbolOf(title string) (string, bool) {
	for _, kw := range []string{"type", "const", "var"} {
		if rest, ok := strings.CutPrefix(title, kw+" ("); ok {
			first, _, _ := strings.Cut(strings.TrimSuffix(rest, ")"), ",")
			return strings.TrimSpace(first), true
		}
	}
	words := strings.Fields(title)
	return words[len(words)-1], false
}

// checkStart checks that a range starts at the keyword of its title. In a group the first line is only "kw (".
func checkStart(t *testing.T, title string, rangeLines []string) {
	t.Helper()
	first := rangeLines[0]
	keyword, _, _ := strings.Cut(title, " ")
	if !strings.HasPrefix(first, keyword+" ") {
		t.Errorf("%q: first line %q does not start with %q", title, first, keyword)
	}
	symbol, group := symbolOf(title)
	if group {
		if !strings.HasPrefix(first, keyword+" (") || !strings.Contains(strings.Join(rangeLines, "\n"), symbol) {
			t.Errorf("%q: the group does not open with \"%s (\" or does not hold %q", title, keyword, symbol)
		}
		return
	}
	if !strings.Contains(first, symbol) {
		t.Errorf("%q: first line %q does not contain %q", title, first, symbol)
	}
}

func TestExtractRealFiles(t *testing.T) {
	paths := []string{
		"../../../domain/docsummary/values.go",
		"../../../archtest/layers.go",
		"../../../infra/fsconfine/read.go",
	}
	for _, p := range paths {
		t.Run(filepath.Base(p), func(t *testing.T) {
			raw, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("read %s: %v", p, err)
			}
			fileLines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
			got, err := gosections.Extractor{}.Extract(string(raw))
			if err != nil {
				t.Fatalf("Extract returned an error: %v", err)
			}
			if len(got) < 5 {
				t.Fatalf("got %d sections, want at least 5: %v", len(got), summarize(got))
			}
			if !strings.HasPrefix(got[0].Title(), "package ") {
				t.Errorf("first section is %q, want the package clause", got[0].Title())
			}
			for i, s := range got {
				r := s.Range()
				if r.Start() < 1 || r.End() > len(fileLines) {
					t.Errorf("%q: range %d-%d lies outside the %d lines of the file", s.Title(), r.Start(), r.End(), len(fileLines))
					continue
				}
				checkStart(t, s.Title(), fileLines[r.Start()-1:r.End()])
				for _, o := range got[i+1:] {
					if r.Start() <= o.Range().End() && o.Range().Start() <= r.End() {
						t.Errorf("%q (%d-%d) overlaps %q (%d-%d)", s.Title(), r.Start(), r.End(), o.Title(), o.Range().Start(), o.Range().End())
					}
					if o.Range().Start() < r.Start() {
						t.Errorf("%q comes after %q but starts before it", o.Title(), s.Title())
					}
				}
			}
		})
	}
}
