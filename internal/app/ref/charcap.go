package ref

import (
	"fmt"
	"strings"
)

const (
	// MaxPageChars caps one page in characters (runes), about 6,000 tokens.
	MaxPageChars = 24000
	// CutMarker ends a page cut inside a line; it is not part of the payload.
	CutMarker = "[cut: line continues]"
)

// CapChars drops the first charOffset runes of line offset, then cuts the page at MaxPageChars runes.
// A cut inside a line sets LineCut and points NextOffset/NextChar at the same line; the marker is appended.
func CapChars(c Chunk, offset, charOffset int) (Chunk, error) {
	text := c.Text
	if charOffset > 0 && text != "" {
		first := text
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			first = text[:nl+1]
		}
		skip, ok := byteIndexAfterRunes(first, charOffset)
		if !ok {
			return Chunk{}, fmt.Errorf("%w: char_offset %d is past the end of line %d", ErrBadRef, charOffset, offset)
		}
		text = text[skip:]
	}
	line, col, count := offset, charOffset, 0
	for i, r := range text {
		if count == MaxPageChars {
			out := Chunk{Text: text[:i], TotalLines: c.TotalLines}
			nextLine := line
			out.NextOffset = &nextLine
			if col > 0 {
				nextChar := col
				out.Text += CutMarker
				out.LineCut, out.NextChar = true, &nextChar
			}
			return out, nil
		}
		count++
		if r == '\n' {
			line, col = line+1, 0
		} else {
			col++
		}
	}
	c.Text = text
	return c, nil
}

// byteIndexAfterRunes returns the byte index after n runes of s; ok is false when s has n runes or fewer.
func byteIndexAfterRunes(s string, n int) (int, bool) {
	seen := 0
	for i := range s {
		if seen == n {
			return i, true
		}
		seen++
	}
	return 0, false
}
