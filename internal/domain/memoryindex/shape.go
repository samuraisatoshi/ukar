package memoryindex

import (
	"fmt"
	"strings"
)

// Shape is the form of a line of the index.
type Shape string

const (
	// ShapePlain is "- file.md — hook". The file name already holds the words of the name, so the line has no label.
	// The measure on 90 memories: the same retrieval as the link shape, with 26% fewer tokens (CD-MEMORY-OLLAMA-OPTIMIZER).
	ShapePlain Shape = "plain"
	// ShapeLink is "- [label](file.md) — hook", the form of the Claude Code convention.
	ShapeLink Shape = "link"
)

// Shapes lists the shapes that a rebuild can write.
func Shapes() []Shape { return []Shape{ShapePlain, ShapeLink} }

// ParseShape reads a shape. An unknown shape is an error.
func ParseShape(s string) (Shape, error) {
	v := Shape(strings.ToLower(strings.TrimSpace(s)))
	for _, k := range Shapes() {
		if k == v {
			return v, nil
		}
	}
	return "", fmt.Errorf("%w: unknown line shape %q: use plain or link", ErrInvalid, s)
}
