package ref

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// payload100KB builds about 100 KB of numbered lines with multibyte runes.
func payload100KB(sep string, trailing bool) string {
	var b strings.Builder
	for i := 0; b.Len() < 100*1024; i++ {
		if i > 0 {
			b.WriteString(sep)
		}
		fmt.Fprintf(&b, "linha %05d ação ✓ — payload", i)
	}
	if trailing {
		b.WriteString(sep)
	}
	return b.String()
}

func TestPageLines_RejoinLosesNoByte(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
	}{
		{"lf trailing default limit", payload100KB("\n", true), 0},
		{"lf no trailing", payload100KB("\n", false), 97},
		{"crlf trailing", payload100KB("\r\n", true), 120},
		{"single line no newline", "só uma linha", 5},
		{"blank lines", "\n\n\na\n\n", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got strings.Builder
			offset, pages, total := 0, 0, -1
			for {
				c, err := PageLines(tc.text, offset, tc.limit)
				if err != nil {
					t.Fatalf("page at %d: %v", offset, err)
				}
				if total >= 0 && c.TotalLines != total {
					t.Fatalf("total_lines changed: %d then %d", total, c.TotalLines)
				}
				total = c.TotalLines
				got.WriteString(c.Text)
				pages++
				if c.NextOffset == nil {
					break
				}
				if *c.NextOffset <= offset {
					t.Fatalf("next_offset %d does not advance from %d", *c.NextOffset, offset)
				}
				offset = *c.NextOffset
			}
			if got.String() != tc.text {
				t.Fatalf("rejoined %d bytes, want %d (pages=%d)", got.Len(), len(tc.text), pages)
			}
		})
	}
}

func TestPageLines_Bounds(t *testing.T) {
	text := "a\nb\nc\n"
	cases := []struct {
		name     string
		offset   int
		limit    int
		wantText string
		wantNext *int
		wantErr  error
	}{
		{"first page", 0, 2, "a\nb\n", intp(2), nil},
		{"last page has nil next", 2, 2, "c\n", nil, nil},
		{"exact end has nil next", 0, 3, text, nil, nil},
		{"offset past end", 9, 2, "", nil, nil},
		{"negative offset", -1, 2, "", nil, ErrBadRef},
		{"huge limit no overflow", 1, int(^uint(0) >> 1), "b\nc\n", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := PageLines(text, tc.offset, tc.limit)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			if c.Text != tc.wantText || c.TotalLines != 3 {
				t.Fatalf("got %q total %d", c.Text, c.TotalLines)
			}
			if (c.NextOffset == nil) != (tc.wantNext == nil) || (c.NextOffset != nil && *c.NextOffset != *tc.wantNext) {
				t.Fatalf("next = %v, want %v", c.NextOffset, tc.wantNext)
			}
		})
	}
}

func intp(i int) *int { return &i }

func TestParseFormat(t *testing.T) {
	cases := []struct {
		in       string
		kind, id string
		bad      bool
	}{
		{"ref:art:0123456789abcdef", "art", "0123456789abcdef", false},
		{"ref:cardtask:CD-1-T04:report", "cardtask", "CD-1-T04:report", false},
		{"ref:art:", "", "", true},
		{"ref::x", "", "", true},
		{"art:x:y", "", "", true},
		{"ref:art", "", "", true},
		{"", "", "", true},
	}
	for _, tc := range cases {
		kind, id, err := Parse(tc.in)
		if tc.bad {
			if !errors.Is(err, ErrBadRef) {
				t.Errorf("Parse(%q) err = %v, want ErrBadRef", tc.in, err)
			}
			continue
		}
		if err != nil || kind != tc.kind || id != tc.id {
			t.Errorf("Parse(%q) = %q %q %v", tc.in, kind, id, err)
		}
		if Format(kind, id) != tc.in {
			t.Errorf("Format round trip of %q = %q", tc.in, Format(kind, id))
		}
	}
}

type echoResolver struct{ kind string }

func (e echoResolver) Kind() string { return e.kind }
func (e echoResolver) Read(_ context.Context, s Scope, id string, offset, limit int) (Chunk, error) {
	return PageLines(s.WorkspaceID+"|"+id+"\n", offset, limit)
}

func TestRegistry(t *testing.T) {
	g := NewRegistry()
	g.Register(echoResolver{kind: "echo"})
	c, err := g.Resolve(context.Background(), Scope{WorkspaceID: "W"}, "ref:echo:a:b", 0, 0)
	if err != nil || c.Text != "W|a:b\n" {
		t.Fatalf("resolve = %q %v", c.Text, err)
	}
	if _, err := g.Resolve(context.Background(), Scope{}, "ref:nope:x", 0, 0); !errors.Is(err, ErrUnknownRef) {
		t.Fatalf("unknown kind err = %v", err)
	}
	if _, err := g.Resolve(context.Background(), Scope{}, "garbage", 0, 0); !errors.Is(err, ErrBadRef) {
		t.Fatalf("bad ref err = %v", err)
	}
	if _, err := g.Resolve(context.Background(), Scope{}, "ref:echo:x", -3, 0); !errors.Is(err, ErrBadRef) {
		t.Fatalf("negative offset err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate kind did not panic")
		}
	}()
	g.Register(echoResolver{kind: "echo"})
}
