package docsummary

import "testing"

func TestKindOfPath(t *testing.T) {
	cases := map[string]SourceKind{
		"docs/guide.md": KindMarkdown, "README.MD": KindMarkdown, "a/b.markdown": KindMarkdown,
		"internal/a.go": KindGo, "A.GO": KindGo,
		"notes.txt": KindText, "Makefile": KindText, "": KindText, "archive.md.bak": KindText,
	}
	for p, want := range cases {
		if got := KindOfPath(p); got != want {
			t.Errorf("KindOfPath(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestNewSource(t *testing.T) {
	s, err := NewSource("ref:file:docs/a.md", "docs/a.md", KindMarkdown, "# Title\n\nBody\n")
	if err != nil {
		t.Fatal(err)
	}
	if s.Ref() != "ref:file:docs/a.md" || s.Path() != "docs/a.md" || s.Kind() != KindMarkdown || s.Text() != "# Title\n\nBody\n" {
		t.Fatalf("getters: %+v", s)
	}
	if s.Hash() != HashOf("# Title\n\nBody\n") {
		t.Fatal("the hash must be the sha256 of the text")
	}

	cases := []struct {
		name, ref string
		kind      SourceKind
		text      string
		field     string
	}{
		{"no ref", "  ", KindText, "x", "ref"},
		{"unknown kind", "ref:file:a", SourceKind("pdf"), "x", "kind"},
		{"empty text", "ref:file:a", KindText, " \n", "no text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewSource(tc.ref, "a", tc.kind, tc.text)
			wantInvalid(t, err, tc.field)
		})
	}
}

func TestSourceLines(t *testing.T) {
	cases := map[string]int{"one": 1, "one\n": 1, "one\ntwo": 2, "one\ntwo\n": 2, "a\n\nb\n": 3}
	for text, want := range cases {
		s, err := NewSource("ref:x", "x", KindText, text)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Lines(); got != want {
			t.Errorf("Lines(%q) = %d, want %d", text, got, want)
		}
	}
}
