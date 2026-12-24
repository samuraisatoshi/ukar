package memoryindex

import (
	"reflect"
	"testing"
)

func TestLinksReadsPlainLines(t *testing.T) {
	index := "# Index\n\n- a.md — first\n- b.md\n* c.md — star bullet\n  - d.md — indented\n- a.md — again\n"
	want := []string{"a.md", "b.md", "c.md", "d.md"}
	if got := Links(index); !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
}

func TestLinksIgnoresPlainLinesThatAreNotATopicFileOfTheSameFolder(t *testing.T) {
	index := "- e.txt — not markdown\n- sub/c.md — a folder\n- /etc/d.md — absolute\n- https://example.com/p.md — a site\n- c:\\x.md — a drive\nprose a.md in a sentence\n- [x] done a.md\n"
	if got := Links(index); len(got) != 0 {
		t.Fatalf("links = %v, want none", got)
	}
}

func TestLinksReadsAnIndexThatMixesBothShapesInOrder(t *testing.T) {
	index := "# Index\n- [a](a.md) — link\n- b.md — plain\n- [c](c.md)\n- a.md — plain again\n"
	want := []string{"a.md", "b.md", "c.md"}
	if got := Links(index); !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %v, want %v", got, want)
	}
}

func TestLineOfFindsAPlainLineAndAMixedIndexLine(t *testing.T) {
	index := "# Index\n- [a](a.md) — link\n  - b.md — plain\n- aa.md — other\n"
	for file, want := range map[string]string{"a.md": "- [a](a.md) — link", "b.md": "- b.md — plain", "aa.md": "- aa.md — other", "c.md": ""} {
		if got := LineOf(index, file); got != want {
			t.Errorf("LineOf(%s) = %q, want %q", file, got, want)
		}
	}
	if got := LineOf("- ab.md — x", "b.md"); got != "" {
		t.Errorf("a file name that ends with the wanted name is not a match: %q", got)
	}
}

func TestCompareOnAMixedIndexFindsMissingAndBrokenInBothShapes(t *testing.T) {
	es := []Entry{
		mustEntry(t, "a.md", "a", "d", KindUser), mustEntry(t, "b.md", "b", "d", KindUser),
		mustEntry(t, "c.md", "c", "d", KindUser), mustEntry(t, "d.md", "d", "d", KindUser),
	}
	index := "- [a](a.md) — link\n- b.md — plain\n- [gone](gone.md) — broken link\n- lost.md — broken plain\n- MEMORY.md — itself\n"
	got := Compare(es, Links(index))
	if !reflect.DeepEqual(got.Missing, []string{"c.md", "d.md"}) || !reflect.DeepEqual(got.Broken, []string{"gone.md", "lost.md"}) {
		t.Fatalf("coverage = %+v: want c.md and d.md missing, gone.md and lost.md broken, and no complaint about MEMORY.md", got)
	}
}
