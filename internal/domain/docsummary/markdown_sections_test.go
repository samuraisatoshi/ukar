package docsummary

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// mdSection is the title and the 1-based line range of one section.
type mdSection struct {
	title      string
	start, end int
}

func mdSectionsOf(secs []Section) []mdSection {
	out := make([]mdSection, 0, len(secs))
	for _, s := range secs {
		out = append(out, mdSection{s.Title(), s.Range().Start(), s.Range().End()})
	}
	return out
}

// mdLines joins the lines with LF and ends the text with one newline.
func mdLines(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

// mustMarkdownSections fails the test when the scanner returns an error: it must never do so.
func mustMarkdownSections(t *testing.T, text string) []Section {
	t.Helper()
	secs, err := ExtractMarkdownSections(text)
	if err != nil {
		t.Fatalf("ExtractMarkdownSections(%q): %v", text, err)
	}
	return secs
}

func TestExtractMarkdownSections(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []mdSection
	}{
		{"empty text", "", nil},
		{"only a newline", "\n", nil},
		{"no heading", mdLines("plain text", "", "more text"), nil},
		{"one heading", mdLines("# Title", "body"), []mdSection{{"Title", 1, 2}}},
		{"nested h1 h2 h3 h2", mdLines("# A", "text", "## B", "### C", "## D", "tail"),
			[]mdSection{{"A", 1, 6}, {"B", 3, 4}, {"C", 4, 4}, {"D", 5, 6}}},
		{"sibling h2 sections", mdLines("## One", "x", "## Two", "y"),
			[]mdSection{{"One", 1, 2}, {"Two", 3, 4}}},
		{"h1 after a deeper h3", mdLines("## a", "### b", "x", "# c", "y"),
			[]mdSection{{"a", 1, 3}, {"b", 2, 3}, {"c", 4, 5}}},
		{"h6 is a heading, h7 is not", mdLines("###### six", "####### seven"), []mdSection{{"six", 1, 2}}},
		{"backtick fence hides headings", mdLines("# Top", "```sh", "# comment", "## also", "```", "## Real", "z"),
			[]mdSection{{"Top", 1, 7}, {"Real", 6, 7}}},
		{"tilde fence hides headings", mdLines("# Top", "~~~", "# no", "~~~", "## Real"),
			[]mdSection{{"Top", 1, 5}, {"Real", 5, 5}}},
		{"a longer fence needs a closing run as long", mdLines("# a", "````", "```", "# in", "````", "# b"),
			[]mdSection{{"a", 1, 5}, {"b", 6, 6}}},
		{"a fence line with an info string does not close", mdLines("# a", "```", "```go", "# in", "```", "# b"),
			[]mdSection{{"a", 1, 5}, {"b", 6, 6}}},
		{"a closing fence may have trailing spaces", mdLines("# a", "```", "# in", "```  ", "# b"),
			[]mdSection{{"a", 1, 4}, {"b", 5, 5}}},
		{"the other fence character does not close", mdLines("~~~", "```", "# in", "~~~", "# out"),
			[]mdSection{{"out", 5, 5}}},
		{"an unclosed fence runs to the end", mdLines("# a", "```", "# b"), []mdSection{{"a", 1, 3}}},
		{"a backtick in the info string is no fence", mdLines("# a", "```x``` y", "## b"),
			[]mdSection{{"a", 1, 3}, {"b", 3, 3}}},
		{"front matter hides a line with a hash", mdLines("---", "# not a heading", "title: x", "---", "# Real", "body"),
			[]mdSection{{"Real", 5, 6}}},
		{"unclosed front matter is not front matter", mdLines("---", "# A", "body"), []mdSection{{"A", 2, 3}}},
		{"front matter only at line 1", mdLines("", "---", "# A", "---", "# B"),
			[]mdSection{{"A", 3, 4}, {"B", 5, 5}}},
		{"closing run of hash", mdLines("# Title ##", "x", "## Two #  ", "y"),
			[]mdSection{{"Title", 1, 4}, {"Two", 3, 4}}},
		{"a hash glued to the text stays", mdLines("# C#", "## F# ##"), []mdSection{{"C#", 1, 2}, {"F#", 2, 2}}},
		{"headings with no text are skipped", mdLines("# A", "#", "# ", "## ##", "body", "# B"),
			[]mdSection{{"A", 1, 5}, {"B", 6, 6}}},
		{"lines that are not headings", mdLines("#nospace", " # one space", "\t# tab", "    # four spaces", "#\ttab after hash"), nil},
		{"the title is trimmed", mdLines("#   Spaced   title  "), []mdSection{{"Spaced   title", 1, 1}}},
		{"last section ends at the last line", "# A\nx\n## B\ny\nz", []mdSection{{"A", 1, 5}, {"B", 3, 5}}},
		{"a trailing newline adds no line", "# A\nx\ny\n", []mdSection{{"A", 1, 3}}},
		{"a second trailing newline adds a line", "# A\nx\ny\n\n", []mdSection{{"A", 1, 4}}},
		{"heading on the last line", "x\n# A", []mdSection{{"A", 2, 2}}},
		{"CRLF is LF", "# A\r\nbody\r\n## B\r\nx\r\n", []mdSection{{"A", 1, 4}, {"B", 3, 4}}},
		{"CRLF in front matter and fence", "---\r\n# x\r\n---\r\n```\r\n# y\r\n```\r\n# R\r\n", []mdSection{{"R", 7, 7}}},
		{"a byte order mark does not hide the first heading", "\xef\xbb\xbf# A\nx\n", []mdSection{{"A", 1, 2}}},
		{"a long title is cut at the limit", "# " + strings.Repeat("é", 250) + "\n",
			[]mdSection{{strings.Repeat("é", MaxTitleRunes), 1, 1}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := mdSectionsOf(mustMarkdownSections(t, c.text))
			if !slices.Equal(got, c.want) {
				t.Errorf("text %q\n got %v\nwant %v", c.text, got, c.want)
			}
		})
	}
}

func TestMarkdownExtractor_Extract(t *testing.T) {
	text := mdLines("# A", "## B")
	got, err := MarkdownExtractor{}.Extract(text)
	if err != nil {
		t.Fatalf("Extract returned an error: %v", err)
	}
	if want := []mdSection{{"A", 1, 2}, {"B", 2, 2}}; !slices.Equal(mdSectionsOf(got), want) {
		t.Errorf("got %v, want %v", mdSectionsOf(got), want)
	}
}

func TestMarkdownExtractor_Supports(t *testing.T) {
	for _, kind := range []SourceKind{KindMarkdown, KindGo, KindText, "", "Markdown"} {
		if got, want := (MarkdownExtractor{}).Supports(kind), kind == KindMarkdown; got != want {
			t.Errorf("Supports(%q) = %v, want %v", kind, got, want)
		}
	}
}

// mdDoc is a random document and what the generator knows about its headings.
type mdDoc struct {
	text   string
	levels []int
	lines  []int
}

// Body words cannot start a heading, a fence or a front matter line.
var mdBodyWords = []string{"alpha", "beta", "gamma", "delta", "x", "42", "a-b", "c.d"}

// randomMarkdownDoc has 1 to 40 lines. One line at least is a heading, of level 1 to 4, titled H0, H1 and so on.
func randomMarkdownDoc(r *rand.Rand) mdDoc {
	n := 1 + r.Intn(40)
	forced := r.Intn(n)
	var d mdDoc
	lines := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if i == forced || r.Intn(10) < 3 {
			level := 1 + r.Intn(4)
			lines = append(lines, fmt.Sprintf("%s H%d", strings.Repeat("#", level), len(d.levels)))
			d.levels = append(d.levels, level)
			d.lines = append(d.lines, i+1)
			continue
		}
		words := make([]string, r.Intn(4))
		for w := range words {
			words[w] = mdBodyWords[r.Intn(len(mdBodyWords))]
		}
		lines = append(lines, strings.Join(words, " "))
	}
	d.text = strings.Join(lines, "\n")
	if r.Intn(2) == 0 {
		d.text += "\n"
	}
	return d
}

// checkMarkdownProperties checks the three range properties and the exact end of each section.
// It returns how many nesting pairs it checked.
func checkMarkdownProperties(t *testing.T, id int, d mdDoc, total int) (nested int) {
	t.Helper()
	secs := mdSectionsOf(mustMarkdownSections(t, d.text))
	if len(secs) != len(d.levels) {
		t.Fatalf("doc %d: %d sections for %d headings, text %q", id, len(secs), len(d.levels), d.text)
	}
	for i, s := range secs {
		if s.title != fmt.Sprintf("H%d", i) || s.start != d.lines[i] {
			t.Fatalf("doc %d: section %d is %v, want title H%d at line %d, text %q", id, i, s, i, d.lines[i], d.text)
		}
		if s.start < 1 || s.start > s.end || s.end > total {
			t.Fatalf("doc %d: section %v is outside 1..%d, text %q", id, s, total, d.text)
		}
		wantEnd := total
		for k := i + 1; k < len(secs); k++ {
			if d.levels[k] <= d.levels[i] {
				wantEnd = d.lines[k] - 1
				break
			}
		}
		if s.end != wantEnd {
			t.Fatalf("doc %d: section %v ends at %d, want %d, text %q", id, s, s.end, wantEnd, d.text)
		}
	}
	for j := range secs {
		for i := j + 1; i < len(secs); i++ {
			if d.levels[i] == d.levels[j] && secs[j].end >= secs[i].start {
				t.Fatalf("doc %d: same level sections %v and %v overlap, text %q", id, secs[j], secs[i], d.text)
			}
		}
	}
	for i := range secs {
		for j := i - 1; j >= 0; j-- {
			if d.levels[j] >= d.levels[i] {
				continue
			}
			if secs[i].start < secs[j].start || secs[i].end > secs[j].end {
				t.Fatalf("doc %d: section %v is outside its parent %v, text %q", id, secs[i], secs[j], d.text)
			}
			nested++
			break
		}
	}
	return nested
}

func TestExtractMarkdownSections_Property(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	nested := 0
	for id := 0; id < 100; id++ {
		d := randomMarkdownDoc(r)
		src, err := NewSource("ref:file:doc.md", "doc.md", KindMarkdown, d.text)
		if err != nil {
			t.Fatalf("doc %d: %v, text %q", id, err, d.text)
		}
		nested += checkMarkdownProperties(t, id, d, src.Lines())
	}
	if nested == 0 {
		t.Fatal("the property test never met a nested section, so it checks nothing about nesting")
	}
}
