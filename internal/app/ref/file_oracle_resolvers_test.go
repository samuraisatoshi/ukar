package ref

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

type fakeFiles map[string]string

func (f fakeFiles) ReadLines(_ context.Context, _ string, path string, from, to int) ([]string, error) {
	s, ok := f[path]
	if !ok {
		return nil, fmt.Errorf("%w: file %s not found", ErrUnknownRef, path)
	}
	lines := SplitLines(s)
	if from > 0 {
		if from > len(lines) {
			return nil, nil
		}
		if to > len(lines) {
			to = len(lines)
		}
		lines = lines[from-1 : to]
	}
	return lines, nil
}

type fakeOracle map[string]string

func (f fakeOracle) GetOracle(_ context.Context, id string) (vector.Match, bool, error) {
	text, ok := f[id]
	return vector.Match{ID: id, Metadata: map[string]string{"_text": text}}, ok, nil
}

// pageRef reads every page of reference through the registry and joins the text.
func pageRef(t *testing.T, reg *Registry, reference string, limit int) (string, int) {
	t.Helper()
	var sb strings.Builder
	p, pages := Page{Limit: limit}, 0
	for {
		c, err := reg.ResolvePage(context.Background(), Scope{WorkspaceID: "ws"}, reference, p)
		if err != nil {
			t.Fatalf("read %s page %d: %v", reference, pages, err)
		}
		pages++
		if c.LineCut {
			sb.WriteString(strings.TrimSuffix(c.Text, CutMarker))
		} else {
			sb.WriteString(c.Text)
		}
		if c.NextOffset == nil {
			return sb.String(), pages
		}
		p.Offset, p.CharOffset = *c.NextOffset, 0
		if c.NextChar != nil {
			p.CharOffset = *c.NextChar
		}
	}
}

func TestFileResolver_RangeAndPaging(t *testing.T) {
	var src strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&src, "line %d\n", i)
	}
	reg := NewRegistry()
	reg.Register(NewFileResolver(fakeFiles{"a.go": src.String()}))
	if got, pages := pageRef(t, reg, Format("file", "a.go"), 7); got != src.String() || pages != 8 {
		t.Fatalf("whole-file pages do not join (%d pages)", pages)
	}
	got, _ := pageRef(t, reg, Format("file", "a.go#L10-12"), 2)
	if got != "line 10\nline 11\nline 12\n" {
		t.Fatalf("range read wrong: %q", got)
	}
	if got, _ := pageRef(t, reg, Format("file", "a.go#L49-90"), 0); got != "line 49\nline 50\n" {
		t.Fatalf("range past the end must stop at the last line: %q", got)
	}
	for _, id := range []string{"a.go#L60-61", "a.go#L5-2", "a.go#L0-3"} {
		if _, err := reg.Resolve(context.Background(), Scope{WorkspaceID: "ws"}, Format("file", id), 0, 0); !errors.Is(err, ErrBadRef) {
			t.Errorf("%s: want ErrBadRef, got %v", id, err)
		}
	}
	if _, err := reg.Resolve(context.Background(), Scope{WorkspaceID: "ws"}, Format("file", "none.go"), 0, 0); !errors.Is(err, ErrUnknownRef) {
		t.Fatalf("missing file: want ErrUnknownRef, got %v", err)
	}
}

func TestOracleResolver_PagingAndNotFound(t *testing.T) {
	text := strings.Repeat("oracle guide line\n", 300)
	reg := NewRegistry()
	reg.Register(NewOracleResolver(fakeOracle{"guide.md#3": text}, func(m vector.Match) string { return m.Metadata["_text"] }))
	got, pages := pageRef(t, reg, Format("oracle", "guide.md#3"), 100)
	if got != text || pages != 3 {
		t.Fatalf("oracle pages do not join (%d pages)", pages)
	}
	_, err := reg.Resolve(context.Background(), Scope{}, Format("oracle", "nope#0"), 0, 0)
	if !errors.Is(err, ErrUnknownRef) || !strings.Contains(err.Error(), "nope#0") {
		t.Fatalf("unknown oracle id: want ErrUnknownRef with the id, got %v", err)
	}
}
