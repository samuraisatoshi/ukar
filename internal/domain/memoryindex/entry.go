// Package memoryindex holds the pure rules that build the memory index of the agents from the topic files.
// It imports the standard library only (CD-AGENT-RULES-SINGLE-SOURCE).
package memoryindex

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalid marks a value that breaks a rule of this package.
var ErrInvalid = errors.New("memoryindex: invalid value")

// IndexFile is the name of the index file. It is never a topic file.
const IndexFile = "MEMORY.md"

// Kind is the type of a memory.
type Kind string

// The kinds of memory.
const (
	KindUser      Kind = "user"
	KindFeedback  Kind = "feedback"
	KindReference Kind = "reference"
	KindProject   Kind = "project"
)

// Kinds lists the kinds in the order of the sections of the index.
func Kinds() []Kind { return []Kind{KindUser, KindFeedback, KindReference, KindProject} }

// ParseKind reads a kind. An unknown kind is an error.
func ParseKind(s string) (Kind, error) {
	k := Kind(strings.ToLower(strings.TrimSpace(s)))
	for _, v := range Kinds() {
		if v == k {
			return k, nil
		}
	}
	return "", fmt.Errorf("%w: unknown memory type %q", ErrInvalid, s)
}

// Entry is one topic file of the memory. It is immutable.
type Entry struct {
	file        string
	name        string
	description string
	kind        Kind
	opening     string
}

// NewEntry returns an entry. The file is the name of a .md file with no folder, and it is not the index.
// The opening is the start of the body. The retrieval check uses it, and it may be empty.
func NewEntry(file, name, description string, kind Kind, opening string) (Entry, error) {
	switch {
	case !strings.HasSuffix(file, ".md") || strings.ContainsAny(file, "/\\") || file == IndexFile:
		return Entry{}, fmt.Errorf("%w: %q is not the name of a topic file", ErrInvalid, file)
	case strings.TrimSpace(name) == "":
		return Entry{}, fmt.Errorf("%w: the topic file %s has no name", ErrInvalid, file)
	case strings.TrimSpace(description) == "":
		return Entry{}, fmt.Errorf("%w: the topic file %s has no description", ErrInvalid, file)
	}
	if _, err := ParseKind(string(kind)); err != nil {
		return Entry{}, fmt.Errorf("topic file %s: %w", file, err)
	}
	return Entry{file: file, name: strings.TrimSpace(name), description: strings.Join(strings.Fields(description), " "), kind: kind, opening: opening}, nil
}

// File is the name of the topic file.
func (e Entry) File() string { return e.file }

// Name is the name from the frontmatter.
func (e Entry) Name() string { return e.name }

// Description is the one-line description from the frontmatter, with single spaces.
func (e Entry) Description() string { return e.description }

// Kind is the type of the memory.
func (e Entry) Kind() Kind { return e.kind }

// Opening is the start of the body.
func (e Entry) Opening() string { return e.opening }

var typePrefixes = []string{"feedback-", "reference-", "project-", "user-", "ukar-"}

// Label is the name as words: one type prefix is dropped, and each hyphen becomes a space.
func (e Entry) Label() string {
	n := e.name
	for _, p := range typePrefixes {
		if rest, ok := strings.CutPrefix(n, p); ok && rest != "" {
			n = rest
			break
		}
	}
	return strings.ReplaceAll(n, "-", " ")
}

// Line is the line of the index in the given shape, and the description cut to hookChars characters.
// With hookChars of 0 or less, the line has no description. A shape that is not link is plain.
func (e Entry) Line(shape Shape, hookChars int) string {
	var line string
	if shape == ShapeLink {
		line = fmt.Sprintf("- [%s](%s)", e.Label(), e.file)
	} else {
		line = "- " + e.file
	}
	if hook := Cut(e.description, hookChars); hook != "" {
		line += " — " + hook
	}
	return line
}
