package source

import (
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

func TestParseTarget_PathForms(t *testing.T) {
	cases := []struct {
		target string
		want   string
	}{
		{"docs/a.md", "docs/a.md"},
		{"/abs/dir/x.go", "/abs/dir/x.go"},
		{"docs/a#b.md", "docs/a#b.md"},
		{"ref:file:docs/a.md", "docs/a.md"},
		{"ref:file:/abs/dir/x.go", "/abs/dir/x.go"},
		{"ref:file:docs/a:b.md", "docs/a:b.md"},
	}
	for _, c := range cases {
		got, err := parseTarget(c.target)
		if err != nil {
			t.Fatalf("parseTarget(%q): %v", c.target, err)
		}
		if got != c.want {
			t.Errorf("parseTarget(%q) = %q, want %q", c.target, got, c.want)
		}
	}
}

func TestParseTarget_RangeIsNotSupported(t *testing.T) {
	_, err := parseTarget("ref:file:docs/a.md#L1-5")
	if err == nil {
		t.Fatal("want an error for a ref with a range")
	}
	for _, part := range []string{"range", "first delivery", "docs/a.md#L1-5"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err, part)
		}
	}
}

func TestParseTarget_OtherKindsAreNotSupported(t *testing.T) {
	cases := []struct {
		target string
		kind   string
	}{
		{"ref:card:CD-1:description", "card"},
		{"ref:cardtask:CT-1:contract", "cardtask"},
		{"ref:oracle:guide-1", "oracle"},
		{"ref:art:art-1", "art"},
		{"ref:weird:x", "weird"},
		{"ref:", ""},
	}
	for _, c := range cases {
		_, err := parseTarget(c.target)
		if err == nil {
			t.Fatalf("parseTarget(%q): want an error", c.target)
		}
		want := "the ref kind " + `"` + c.kind + `"` + " is not supported in the first delivery"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("parseTarget(%q) error %q does not contain %q", c.target, err, want)
		}
	}
}

func TestParseTarget_EmptyPathIsInvalid(t *testing.T) {
	for _, target := range []string{"", "   ", "ref:file:", "ref:file", "ref:file:  ", "a\x00b", "ref:file:a\x00b"} {
		_, err := parseTarget(target)
		if !errors.Is(err, ds.ErrInvalid) {
			t.Errorf("parseTarget(%q) error = %v, want ds.ErrInvalid", target, err)
		}
	}
}
