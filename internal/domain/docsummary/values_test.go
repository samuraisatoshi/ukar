package docsummary

import (
	"errors"
	"strings"
	"testing"
)

// wantInvalid asserts that err wraps ErrInvalid and its text names the field.
func wantInvalid(t *testing.T, err error, field string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want an error that names %q, got nil", field)
	}
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error %q must wrap ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), field) {
		t.Fatalf("error %q must name %q", err, field)
	}
}

func TestParseSummaryType(t *testing.T) {
	for _, ok := range []string{"overview", "sections", "fit"} {
		if got, err := ParseSummaryType(ok); err != nil || string(got) != ok {
			t.Errorf("%q: got %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "Overview", "topics", " fit"} {
		_, err := ParseSummaryType(bad)
		wantInvalid(t, err, "type")
	}
	if TypeSections.UsesModel() || !TypeOverview.UsesModel() || !TypeFit.UsesModel() {
		t.Error("only the sections type is deterministic")
	}
}

func TestParseVerdict(t *testing.T) {
	for _, ok := range []string{"yes", "partial", "no"} {
		if _, err := ParseVerdict(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "maybe", "YES"} {
		_, err := ParseVerdict(bad)
		wantInvalid(t, err, "verdict")
	}
}

func TestNewRange(t *testing.T) {
	cases := []struct {
		name       string
		start, end int
		field      string
	}{
		{"one line", 1, 1, ""},
		{"many lines", 3, 90, ""},
		{"zero start", 0, 5, "start"},
		{"negative start", -2, 5, "start"},
		{"end before start", 9, 4, "end"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewRange(tc.start, tc.end)
			if tc.field != "" {
				wantInvalid(t, err, tc.field)
				return
			}
			if err != nil || r.Start() != tc.start || r.End() != tc.end {
				t.Fatalf("got %+v, %v", r, err)
			}
		})
	}
}

func TestRangeRefIn(t *testing.T) {
	r, _ := NewRange(3, 9)
	if got := r.RefIn("ref:file:internal/a.go"); got != "ref:file:internal/a.go#L3-9" {
		t.Fatalf("ref = %q", got)
	}
}

func TestNewSection(t *testing.T) {
	r, _ := NewRange(1, 4)
	if s, err := NewSection("  Intro  ", r); err != nil || s.Title() != "Intro" || s.Range() != r {
		t.Fatalf("trim: %+v %v", s, err)
	}
	_, err := NewSection("   ", r)
	wantInvalid(t, err, "title")
	_, err = NewSection(strings.Repeat("x", MaxTitleRunes+1), r)
	wantInvalid(t, err, "title")
	if _, err := NewSection(strings.Repeat("x", MaxTitleRunes), r); err != nil {
		t.Fatalf("%d characters are allowed: %v", MaxTitleRunes, err)
	}
	_, err = NewSection("Intro", Range{})
	wantInvalid(t, err, "range")
}

func TestNewNeed(t *testing.T) {
	if n, err := NewNeed("  find the cache rules "); err != nil || n.String() != "find the cache rules" {
		t.Fatalf("trim: %q %v", n, err)
	}
	_, err := NewNeed(" \n")
	wantInvalid(t, err, "need")
	_, err = NewNeed(strings.Repeat("é", MaxNeedRunes+1))
	wantInvalid(t, err, "need")
	if _, err := NewNeed(strings.Repeat("é", MaxNeedRunes)); err != nil {
		t.Fatalf("%d characters (runes, not bytes) are allowed: %v", MaxNeedRunes, err)
	}
}

func TestSourceHash(t *testing.T) {
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashOf("abc").String(); got != abc {
		t.Fatalf("HashOf(abc) = %s, want %s", got, abc)
	}
	if h, err := NewSourceHash(abc); err != nil || h != HashOf("abc") {
		t.Fatalf("a valid hash must equal the computed one: %v", err)
	}
	for name, bad := range map[string]string{"short": "abc", "empty": "", "upper case": strings.ToUpper(abc), "not hex": strings.Repeat("z", 64)} {
		if _, err := NewSourceHash(bad); err == nil || !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "hash") {
			t.Errorf("%s: want an invalid-hash error, got %v", name, err)
		}
	}
}
