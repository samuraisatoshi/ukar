// Package agentrules holds the pure rules that audit the instruction files of the agents.
// It imports the standard library only (CD-AGENT-RULES-SINGLE-SOURCE).
package agentrules

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// ErrInvalid marks a value that breaks a rule of this package.
var ErrInvalid = errors.New("agentrules: invalid value")

// CharsPerToken is the estimate of the UKAR: one token is 4 characters.
const CharsPerToken = 4

// Layer is one instruction text that an agent reads. It is immutable.
// An eager layer loads at each session start and after each compaction. The others load on demand.
type Layer struct {
	name  string
	text  string
	eager bool
}

// NewLayer returns an on-demand layer. The name must not be empty.
func NewLayer(name, text string) (Layer, error) {
	if name == "" {
		return Layer{}, fmt.Errorf("%w: a layer needs a name", ErrInvalid)
	}
	return Layer{name: name, text: text}, nil
}

// AsEager returns a copy of the layer that loads at each session start and after each compaction.
func (l Layer) AsEager() Layer {
	l.eager = true
	return l
}

// Name is the name that the reports show.
func (l Layer) Name() string { return l.name }

// Text is the content of the layer.
func (l Layer) Text() string { return l.text }

// Eager reports that the layer loads at each session start and after each compaction.
func (l Layer) Eager() bool { return l.eager }

// Chars is the number of characters of the text.
func (l Layer) Chars() int { return utf8.RuneCountInString(l.text) }

// Tokens estimates the tokens: the characters divided by 4, rounded up.
func (l Layer) Tokens() int { return (l.Chars() + CharsPerToken - 1) / CharsPerToken }
