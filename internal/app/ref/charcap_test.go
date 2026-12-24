package ref

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

type textResolver struct{ text string }

func (t textResolver) Kind() string { return "txt" }
func (t textResolver) Read(_ context.Context, _ Scope, _ string, offset, limit int) (Chunk, error) {
	return PageLines(t.text, offset, limit)
}

func registryFor(text string) *Registry {
	g := NewRegistry()
	g.Register(textResolver{text: text})
	return g
}

// pageAll follows next_offset/next_char to the end, strips cut markers and returns the joined text.
func pageAll(t *testing.T, g *Registry, limit int) (string, int) {
	t.Helper()
	var b strings.Builder
	p, pages := Page{Limit: limit}, 0
	for ; pages < 10000; pages++ {
		c, err := g.ResolvePage(context.Background(), Scope{}, "ref:txt:x", p)
		if err != nil {
			t.Fatalf("page %+v: %v", p, err)
		}
		text := c.Text
		if c.LineCut {
			if !strings.HasSuffix(text, CutMarker) || c.NextChar == nil || c.NextOffset == nil {
				t.Fatalf("line cut without marker or next_char: %+v", c)
			}
			text = strings.TrimSuffix(text, CutMarker)
		} else if c.NextChar != nil {
			t.Fatalf("next_char set without line_cut")
		}
		if n := utf8.RuneCountInString(text); n > MaxPageChars {
			t.Fatalf("page of %d runes exceeds the cap", n)
		}
		b.WriteString(text)
		if c.NextOffset == nil {
			return b.String(), pages + 1
		}
		p.Offset, p.CharOffset = *c.NextOffset, 0
		if c.NextChar != nil {
			p.CharOffset = *c.NextChar
		}
	}
	t.Fatal("paging did not end")
	return "", 0
}

func TestCapChars_LongLinesRejoinExactly(t *testing.T) {
	longASCII := strings.Repeat("0123456789", 10*1024)
	longMulti := strings.Repeat("ação✓—", 100*1024/12)
	mixed := "short\n" + strings.Repeat("x", 60000) + "\nend\n" + strings.Repeat("y\n", 500)
	exact := strings.Repeat("z", MaxPageChars-1) + "\n" + strings.Repeat("w", 10)
	invalid := strings.Repeat("ab\xffc", 20000)
	cases := []struct {
		name     string
		text     string
		limit    int
		minPages int
	}{
		{"one 100 KB line, no newline", longASCII, 0, 5},
		{"one 100 KB multibyte line, trailing newline", longMulti + "\n", 0, 2},
		{"long line among short ones", mixed, 400, 3},
		{"cut lands on a line boundary", exact, 0, 2},
		{"invalid utf-8 bytes", invalid, 0, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, pages := pageAll(t, registryFor(tc.text), tc.limit)
			if got != tc.text {
				t.Fatalf("rejoined %d bytes, want %d", len(got), len(tc.text))
			}
			if pages < tc.minPages {
				t.Fatalf("pages = %d, want >= %d", pages, tc.minPages)
			}
		})
	}
}

func TestCapChars_CutFields(t *testing.T) {
	g := registryFor(strings.Repeat("q", 30000) + "\nnext\n")
	c, err := g.ResolvePage(context.Background(), Scope{}, "ref:txt:x", Page{})
	if err != nil {
		t.Fatal(err)
	}
	if !c.LineCut || *c.NextOffset != 0 || *c.NextChar != MaxPageChars || c.TotalLines != 2 {
		t.Fatalf("first page fields: cut=%v next=%v char=%v total=%d", c.LineCut, *c.NextOffset, c.NextChar, c.TotalLines)
	}
	c, err = g.ResolvePage(context.Background(), Scope{}, "ref:txt:x", Page{CharOffset: MaxPageChars})
	if err != nil || c.LineCut || c.NextOffset != nil || c.Text != strings.Repeat("q", 6000)+"\nnext\n" {
		t.Fatalf("second page: %q %+v %v", c.Text[:10], c, err)
	}
	for _, bad := range []Page{{CharOffset: 30001}, {CharOffset: -1}, {Offset: 1, CharOffset: 5}} {
		if _, err := g.ResolvePage(context.Background(), Scope{}, "ref:txt:x", bad); !errors.Is(err, ErrBadRef) {
			t.Fatalf("page %+v: err = %v, want ErrBadRef", bad, err)
		}
	}
}

func TestEffectiveLimit_Cap(t *testing.T) {
	g := registryFor(strings.Repeat("l\n", 2000))
	c, err := g.ResolvePage(context.Background(), Scope{}, "ref:txt:x", Page{Limit: 5000})
	if err != nil || *c.NextOffset != MaxLimit || strings.Count(c.Text, "\n") != MaxLimit {
		t.Fatalf("limit not capped: next=%v err=%v", c.NextOffset, err)
	}
	for in, want := range map[int]int{0: 120, -3: 120, 7: 7, 400: 400, 401: 400} {
		if got := EffectiveLimit(in); got != want {
			t.Errorf("EffectiveLimit(%d) = %d, want %d", in, got, want)
		}
	}
}
