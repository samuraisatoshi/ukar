package wire

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestResolve(t *testing.T) {
	cases := map[string]Format{"": FormatFull, "full": FormatFull, "BRIEF": FormatBrief, "receipt": FormatReceipt}
	for in, want := range cases {
		if got, err := (Opts{Format: in}).Resolve(); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, _ := (Opts{Format: "brief", Full: true}).Resolve(); got != FormatFull {
		t.Error("full=true must win over format")
	}
	if _, err := (Opts{Format: "tiny"}).Resolve(); err == nil {
		t.Error("unknown format must fail")
	}
}

func TestCutRunes(t *testing.T) {
	s := strings.Repeat("ç😀", 50)
	c, cut := CutRunes(s, 7)
	if !cut || !utf8.ValidString(c) || !strings.HasPrefix(c, "ç😀ç😀ç😀ç…[+93 chars]") {
		t.Fatalf("cut wrong: %q", c)
	}
	if c, cut := CutRunes("abc", 3); cut || c != "abc" {
		t.Fatal("short text must stay")
	}
}

func TestCursorAndRefs(t *testing.T) {
	if n := NextCursor(10, 10, "abcdef012345"); n != nil {
		t.Fatal("no next at the end")
	}
	next := NextCursor(10, 25, "abcdef012345")
	off, h, err := (Opts{Cursor: *next}).PageCursor()
	if err != nil || off != 10 || h != "abcdef01" || !CursorMatches(h, "abcdef012345") || CursorMatches(h, "ffffff012345") {
		t.Fatalf("cursor round trip: %q %d %q %v", *next, off, h, err)
	}
	for _, bad := range []string{"10", "o10", "o10.abc", "ox.abcdef01"} {
		if _, _, err := (Opts{Cursor: bad}).PageCursor(); err == nil {
			t.Fatalf("cursor %q must fail", bad)
		}
	}
	p, a, b, err := ParseFileRef(FileRef("dir/a b.go", 3, 9))
	if err != nil || p != "dir/a b.go" || a != 3 || b != 9 {
		t.Fatalf("ref round trip: %q %d %d %v", p, a, b, err)
	}
	if _, _, _, err := ParseFileRef("ref:file:x#L5-2"); err == nil {
		t.Fatal("inverted range must fail")
	}
}

func TestWriteFields(t *testing.T) {
	w := httptest.NewRecorder()
	Write(w, 200, map[string]any{"a": 1, "b": "x", "c": true}, []string{"a", "c", "zz"})
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || len(m) != 2 || m["a"] != float64(1) {
		t.Fatalf("projection wrong: %s", w.Body.String())
	}
}
