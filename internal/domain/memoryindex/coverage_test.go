package memoryindex

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSentinelsAreDifferentAndNamed(t *testing.T) {
	all := []error{ErrRefused, ErrConflict, ErrNoMemory, ErrModelFailed, ErrNotLocal, ErrOutsideProjects, ErrInvalid}
	for i, a := range all {
		if !strings.HasPrefix(a.Error(), "memoryindex:") {
			t.Errorf("%v does not name its package", a)
		}
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("%v and %v are the same error", a, b)
			}
		}
	}
}

func TestSumIsTheSHA256InHex(t *testing.T) {
	// The SHA-256 of the empty text and of abc are known values.
	if got := Sum(""); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("Sum(\"\") = %s", got)
	}
	if got := Sum("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("Sum(abc) = %s", got)
	}
}

func TestSnapshotOfHasTheTextAndItsVersion(t *testing.T) {
	s := SnapshotOf("abc")
	if !s.Exists || s.Text != "abc" || s.SHA256 != Sum("abc") {
		t.Fatalf("snapshot = %+v", s)
	}
	if miss := (Snapshot{}); miss.Exists || miss.SHA256 != "" {
		t.Fatalf("the zero snapshot must be a missing file: %+v", miss)
	}
}

func TestMeasure(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want IndexSize
	}{
		{"empty", "", IndexSize{0, 0, 0}},
		{"one line with a new line", "abcd\n", IndexSize{5, 2, 1}},
		{"one line with no new line", "abcd", IndexSize{4, 1, 1}},
		{"three lines", "a\nb\nc\n", IndexSize{6, 2, 3}},
		{"a blank line counts", "a\n\nb\n", IndexSize{5, 2, 3}},
		{"multi byte characters count once", "≤≤≤≤\n", IndexSize{5, 2, 1}},
	}
	for _, c := range cases {
		if got := Measure(c.in); got != c.want {
			t.Errorf("%s: Measure(%q) = %+v, want %+v", c.name, c.in, got, c.want)
		}
	}
}

func TestLinksAreTheFilesOfTheSameFolderInOrderWithoutRepeats(t *testing.T) {
	index := "# Index\n- [a](a.md) — x\n- [b](b.md)\n- [a again](a.md)\n- [site](https://example.com/page.md)\n- [dir](sub/c.md)\n- [abs](/etc/d.md)\n- [txt](e.txt)\n- [win](dir\\f.md)\n"
	if got, want := Links(index), []string{"a.md", "b.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
	if got := Links("no links here"); got != nil {
		t.Fatalf("links = %v, want none", got)
	}
}

func entries(t *testing.T, files ...string) []Entry {
	t.Helper()
	var out []Entry
	for _, f := range files {
		out = append(out, mustEntry(t, f, strings.TrimSuffix(f, ".md"), "d", KindFeedback))
	}
	return out
}

func TestCompareNamesTheMissingFilesAndTheBrokenLinks(t *testing.T) {
	c := Compare(entries(t, "c.md", "a.md", "b.md"), []string{"a.md", "z.md", "y.md", "b.md"})
	if !reflect.DeepEqual(c.Missing, []string{"c.md"}) || !reflect.DeepEqual(c.Broken, []string{"y.md", "z.md"}) {
		t.Fatalf("coverage = %+v, want c.md missing and y.md, z.md broken (sorted)", c)
	}
}

func TestCompareCleanIndexHasNoMissingAndNoBroken(t *testing.T) {
	c := Compare(entries(t, "a.md", "b.md"), []string{"b.md", "a.md"})
	if c.Missing != nil || c.Broken != nil {
		t.Fatalf("coverage = %+v, want none", c)
	}
}

func TestCompareLinkToTheIndexItselfIsNotBroken(t *testing.T) {
	c := Compare(entries(t, "a.md"), []string{"a.md", IndexFile})
	if c.Broken != nil {
		t.Fatalf("broken = %v, want none for a link to the index", c.Broken)
	}
}

func TestCompareNoLinkMeansEveryFileIsMissing(t *testing.T) {
	c := Compare(entries(t, "b.md", "a.md"), nil)
	if !reflect.DeepEqual(c.Missing, []string{"a.md", "b.md"}) {
		t.Fatalf("missing = %v", c.Missing)
	}
}

func TestLineOfIsTheFirstLineThatLinksToTheFile(t *testing.T) {
	index := "# Index\n  - [a](a.md) — first\n- [a2](a.md) — second\n- [b](b.md)\n"
	if got := LineOf(index, "a.md"); got != "- [a](a.md) — first" {
		t.Fatalf("line = %q, want the first line, trimmed", got)
	}
	if got := LineOf(index, "c.md"); got != "" {
		t.Fatalf("line = %q, want empty for a file with no line", got)
	}
	if got := LineOf("- [x](aa.md)", "a.md"); got != "" {
		t.Fatalf("line = %q: aa.md must not match a.md", got)
	}
}

func TestTop3HitsCountsTheQueriesThatFindTheirLine(t *testing.T) {
	lines := [][]float64{{0, 0, 0, 1}, {1, 0, 0, 0}, {0.9, 0.1, 0, 0}, {0.8, 0.2, 0, 0}, {0.7, 0.3, 0, 0}}
	q := []float64{1, 0, 0, 0}
	got, err := Top3Hits([][]float64{q, q, q, q, q}, lines)
	if err != nil || got != 3 {
		t.Fatalf("hits = %d, error = %v, want 3", got, err)
	}
	if _, err := Top3Hits(nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}
