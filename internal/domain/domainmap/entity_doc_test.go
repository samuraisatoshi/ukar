package domainmap

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func docEntity() CodeEntity {
	return CodeEntity{FQN: "pkg.Foo", Name: "Foo", Kind: "func", File: "f.go", Line: 1}
}

func names(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%05d.Run", prefix, i)
	}
	return out
}

// listed counts the edge names of one section and the N of its marker.
func listed(t *testing.T, text, prefix string) (kept, more int) {
	t.Helper()
	kept = strings.Count(text, prefix)
	if i := strings.Index(text, "(+"); i >= 0 {
		if _, err := fmt.Sscanf(text[i:], "(+%d more)", &more); err != nil {
			t.Fatalf("marker not parseable in %q: %v", text[i:], err)
		}
	}
	return kept, more
}

func TestBuildEntityDoc_UnderCapKeepsTheOriginalShape(t *testing.T) {
	got := BuildEntityDoc(docEntity(), []string{"b.Callee", "a.Callee"}, []string{"x.Caller"})
	want := "func Foo pkg.Foo (file: f.go, line: 1) calls: a.Callee, b.Callee called_by: x.Caller"
	if got.Content != want {
		t.Fatalf("content = %q, want %q", got.Content, want)
	}
	if got.Calls != "a.Callee,b.Callee" || got.CalledBy != "x.Caller" {
		t.Fatalf("tags = %q / %q", got.Calls, got.CalledBy)
	}
	if strings.Contains(got.Content, "more)") || strings.Contains(got.Calls, "more)") {
		t.Fatalf("a document under the caps must carry no marker: %q", got.Content)
	}
}

func TestBuildEntityDoc_NoEdgesHasNoSectionsAndEmptyTags(t *testing.T) {
	got := BuildEntityDoc(docEntity(), nil, nil)
	if got.Content != "func Foo pkg.Foo (file: f.go, line: 1)" {
		t.Fatalf("content = %q", got.Content)
	}
	if got.Calls != "" || got.CalledBy != "" {
		t.Fatalf("tags must be empty, got %q / %q", got.Calls, got.CalledBy)
	}
	if got.Revision == "" {
		t.Fatal("revision must be set even without edges")
	}
}

func TestBuildEntityDoc_OverCapIsBoundedAndAccountsForEveryEdge(t *testing.T) {
	const n = 5000
	got := BuildEntityDoc(docEntity(), names("pkg.Callee", n), names("pkg.Caller", n))

	if r := utf8.RuneCountInString(got.Content); r > EntityDocMaxRunes {
		t.Fatalf("content has %d runes, cap %d", r, EntityDocMaxRunes)
	}
	if r := utf8.RuneCountInString(got.Calls); r > EntityTagMaxChars {
		t.Fatalf("calls tag has %d chars, cap %d", r, EntityTagMaxChars)
	}
	if r := utf8.RuneCountInString(got.CalledBy); r > EntityTagMaxChars {
		t.Fatalf("called_by tag has %d chars, cap %d", r, EntityTagMaxChars)
	}

	// Both sections survive (the first list must not starve the second) and each marker
	// says exactly how many edges were dropped.
	callsText, calledByText, ok := strings.Cut(got.Content, " called_by: ")
	if !ok {
		t.Fatalf("called_by section missing: the first list starved the second")
	}
	kept, more := listed(t, callsText, "pkg.Callee")
	if kept == 0 || kept+more != n {
		t.Fatalf("calls: kept %d + more %d != %d", kept, more, n)
	}
	kept, more = listed(t, calledByText, "pkg.Caller")
	if kept == 0 || kept+more != n {
		t.Fatalf("called_by: kept %d + more %d != %d", kept, more, n)
	}
	for _, tag := range []string{got.Calls, got.CalledBy} {
		if !strings.HasSuffix(tag, " more)") {
			t.Fatalf("capped tag must end with the marker: %q", tag[max(0, len(tag)-40):])
		}
	}
	kept, more = listed(t, got.Calls, "pkg.Callee")
	if kept+more != n {
		t.Fatalf("calls tag: kept %d + more %d != %d", kept, more, n)
	}
}

func TestBuildEntityDoc_TheCutNeverSplitsAnEdge(t *testing.T) {
	got := BuildEntityDoc(docEntity(), names("pkg.Callee", 3000), nil)
	body := strings.SplitN(got.Content, " calls: ", 2)[1]
	for _, part := range strings.Split(body, ", ") {
		if strings.HasPrefix(part, "(+") {
			continue
		}
		if !strings.HasSuffix(part, ".Run") {
			t.Fatalf("edge cut in the middle: %q", part)
		}
	}
}

func TestBuildEntityDoc_ExactCapHasNoMarkerAndOneRuneMoreHasOne(t *testing.T) {
	head := "func Foo pkg.Foo (file: f.go, line: 1)"
	label := " calls: "
	fill := EntityDocMaxRunes - utf8.RuneCountInString(head) - utf8.RuneCountInString(label)

	exact := BuildEntityDoc(docEntity(), []string{strings.Repeat("a", fill)}, nil)
	if r := utf8.RuneCountInString(exact.Content); r != EntityDocMaxRunes {
		t.Fatalf("setup: content has %d runes, want exactly %d", r, EntityDocMaxRunes)
	}
	if strings.Contains(exact.Content, "more)") {
		t.Fatalf("exactly at the cap must not be cut")
	}

	over := BuildEntityDoc(docEntity(), []string{strings.Repeat("a", fill+1)}, nil)
	if !strings.HasSuffix(over.Content, "calls: (+1 more)") {
		t.Fatalf("one rune over the cap must become a marker, got %q", over.Content[max(0, len(over.Content)-40):])
	}
	if r := utf8.RuneCountInString(over.Content); r > EntityDocMaxRunes {
		t.Fatalf("over: %d runes", r)
	}
}

func TestBuildEntityDoc_CountsRunesAndNeverSplitsOne(t *testing.T) {
	callees := make([]string, 0, 1500)
	for i := 0; i < 1500; i++ {
		callees = append(callees, fmt.Sprintf("pkg.世界é%04d", i))
	}
	got := BuildEntityDoc(docEntity(), callees, callees)
	for name, s := range map[string]string{"content": got.Content, "calls": got.Calls, "called_by": got.CalledBy} {
		if !utf8.ValidString(s) {
			t.Fatalf("%s is not valid UTF-8: a rune was split", name)
		}
	}
	if r := utf8.RuneCountInString(got.Content); r > EntityDocMaxRunes {
		t.Fatalf("content has %d runes", r)
	}
	if r := utf8.RuneCountInString(got.Calls); r > EntityTagMaxChars {
		t.Fatalf("calls tag has %d chars", r)
	}
}

func TestBuildEntityDoc_IsDeterministicWhateverTheInputOrder(t *testing.T) {
	in := names("pkg.Callee", 4000)
	base := BuildEntityDoc(docEntity(), in, in)

	for seed := int64(1); seed <= 5; seed++ {
		shuffled := append([]string(nil), in...)
		rand.New(rand.NewSource(seed)).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		got := BuildEntityDoc(docEntity(), shuffled, shuffled)
		if got != base {
			t.Fatalf("seed %d: the document depends on the input order", seed)
		}
	}
	if again := BuildEntityDoc(docEntity(), in, in); again != base {
		t.Fatal("two calls with the same input differ")
	}
}

func TestBuildEntityDoc_DuplicateEdgesCountOnce(t *testing.T) {
	got := BuildEntityDoc(docEntity(), []string{"a.B", "a.B", "a.B"}, nil)
	if !strings.HasSuffix(got.Content, "calls: a.B") || got.Calls != "a.B" {
		t.Fatalf("duplicates must collapse: %q / %q", got.Content, got.Calls)
	}
}

func TestBuildEntityDoc_TheHeadIsNeverTruncated(t *testing.T) {
	e := docEntity()
	e.File = "/" + strings.Repeat("deep/", 500) + "f.go" // 2,500+ runes, over the cap on its own
	got := BuildEntityDoc(e, []string{"a.B"}, []string{"c.D"})
	if !strings.HasPrefix(got.Content, "func Foo pkg.Foo (file: "+e.File+", line: 1)") {
		t.Fatal("the head (kind, name, FQN, file, line) must always be complete")
	}
	if !strings.Contains(got.Content, "calls: (+1 more)") || !strings.Contains(got.Content, "called_by: (+1 more)") {
		t.Fatalf("with no room left both lists collapse to markers, got %q", got.Content[len(got.Content)-60:])
	}
}

func TestBuildEntityDoc_RevisionFollowsTheText(t *testing.T) {
	a := BuildEntityDoc(docEntity(), []string{"a.B"}, nil)
	b := BuildEntityDoc(docEntity(), []string{"a.B"}, nil)
	c := BuildEntityDoc(docEntity(), []string{"a.C"}, nil)
	if a.Revision != b.Revision {
		t.Fatal("same text must give the same revision")
	}
	if a.Revision == c.Revision {
		t.Fatal("different text must give a different revision")
	}
	if len(a.Revision) != 16 {
		t.Fatalf("revision %q must be 16 hex chars", a.Revision)
	}
}
