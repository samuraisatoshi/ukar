package ref

import (
	"fmt"
	"strings"
)

const (
	// DefaultLimit is the page size in lines when the caller gives none.
	DefaultLimit = 120
	// MaxLimit is the largest page size in lines; a larger request is cut to it.
	MaxLimit = 400
)

// EffectiveLimit maps a non-positive limit to DefaultLimit and caps it at MaxLimit.
func EffectiveLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}

// PageLines returns lines [offset, offset+limit) of text; joining every page gives back the exact bytes.
func PageLines(text string, offset, limit int) (Chunk, error) {
	return PageSplit(SplitLines(text), offset, limit)
}

// SplitLines splits text after each "\n"; joining the result with "" gives back text.
func SplitLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	return lines
}

// PageSplit pages lines that SplitLines already produced (callers may cache them).
func PageSplit(lines []string, offset, limit int) (Chunk, error) {
	if offset < 0 {
		return Chunk{}, fmt.Errorf("%w: offset %d is negative", ErrBadRef, offset)
	}
	limit = EffectiveLimit(limit)
	total := len(lines)
	if offset >= total {
		return Chunk{TotalLines: total}, nil
	}
	end := offset + limit
	if end > total || end < offset {
		end = total
	}
	c := Chunk{Text: strings.Join(lines[offset:end], ""), TotalLines: total}
	if end < total {
		next := end
		c.NextOffset = &next
	}
	return c, nil
}
