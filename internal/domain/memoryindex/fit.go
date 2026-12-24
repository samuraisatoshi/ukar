package memoryindex

import "unicode/utf8"

// DefaultMaxLine is the longest line of the index, in characters.
const DefaultMaxLine = 120

// MinHookChars is the shortest description that a line keeps. With less room, the line has no description.
const MinHookChars = 10

const hookSeparator = " — "

// LineFor is the line of the index under the options. The description is cut to HookChars,
// and cut more when the line would be longer than MaxLine. With less than MinHookChars of room, the line has no description.
func (e Entry) LineFor(o Options) string {
	line := e.Line(o.Shape, o.HookChars)
	if o.MaxLine <= 0 || utf8.RuneCountInString(line) <= o.MaxLine {
		return line
	}
	bare := e.Line(o.Shape, 0)
	room := o.MaxLine - utf8.RuneCountInString(bare) - utf8.RuneCountInString(hookSeparator)
	if room < MinHookChars {
		return bare
	}
	return bare + hookSeparator + Cut(e.description, room)
}
