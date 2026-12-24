package memoryindex

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const longDesc = "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango"

// withLabel makes an entry whose label has n characters. In the link shape the line with no description has 2n + 18 characters.
// In the plain shape it has n + 14 characters: the file name has n + 12.
func withLabel(t *testing.T, n int) Entry {
	t.Helper()
	name := "feedback-" + strings.Repeat("a", n)
	return mustEntry(t, name+".md", name, longDesc, KindFeedback)
}

func chars(s string) int { return utf8.RuneCountInString(s) }

// linkOptions are the default options in the link shape: the limits of these tests were counted for that shape.
func linkOptions() Options {
	o := DefaultOptions()
	o.Shape = ShapeLink
	return o
}

func TestLineForShortLineIsTheSameAsLine(t *testing.T) {
	e := withLabel(t, 29) // the link has 76 characters and the cut description 39: 118, which fits
	if got := e.LineFor(linkOptions()); got != e.Line(ShapeLink, 40) || chars(got) != 118 {
		t.Fatalf("line = %q (%d characters), want the full line of 118", got, chars(got))
	}
}

func TestLineForShrinksTheDescriptionToTheLineLimit(t *testing.T) {
	e := withLabel(t, 31) // the link has 80 characters and the cut description 39: 122, which is over the limit
	got := e.LineFor(linkOptions())
	if chars(got) > DefaultMaxLine || !strings.Contains(got, " — ") || chars(got) >= chars(e.Line(ShapeLink, 40)) {
		t.Fatalf("line = %q (%d characters), want a shorter description and at most %d characters", got, chars(got), DefaultMaxLine)
	}
}

func TestLineForKeepsTheDescriptionAtTenCharactersOfRoomOrMore(t *testing.T) {
	e := withLabel(t, 44) // the line with no description has 106 characters, so 11 remain for the description
	got := e.LineFor(linkOptions())
	if chars(got) > DefaultMaxLine || !strings.Contains(got, " — ") {
		t.Fatalf("line = %q (%d characters): want a short description that fits", got, chars(got))
	}
}

func TestLineForDropsTheDescriptionBelowTenCharactersOfRoom(t *testing.T) {
	e := withLabel(t, 45) // the line with no description has 108 characters, so 9 remain
	if got := e.LineFor(linkOptions()); got != e.Line(ShapeLink, 0) {
		t.Fatalf("line = %q, want the link only", got)
	}
}

func TestLineForNeverGoesOverTheLimitWhenTheLinkFits(t *testing.T) {
	for n := 1; n <= 51; n++ { // 51: the link alone has 120 characters
		if got := withLabel(t, n).LineFor(linkOptions()); chars(got) > DefaultMaxLine {
			t.Fatalf("label of %d characters: line has %d characters, the limit is %d", n, chars(got), DefaultMaxLine)
		}
	}
}

func TestLineForLinkOverTheLimitStaysTheLinkAndTheBudgetCatchesIt(t *testing.T) {
	e := withLabel(t, 60)
	got := e.LineFor(linkOptions())
	if got != e.Line(ShapeLink, 0) || chars(got) <= DefaultMaxLine {
		t.Fatalf("line = %q: want the bare link, longer than the limit", got)
	}
	if over := CheckBudget(got, DefaultBudget()); len(over) == 0 {
		t.Fatal("the budget must flag a link that is longer than the limit")
	}
}

func TestLineForNoLimitMeansNoShrink(t *testing.T) {
	e := withLabel(t, 60)
	o := linkOptions()
	o.MaxLine = 0
	if got := e.LineFor(o); got != e.Line(ShapeLink, 40) {
		t.Fatalf("line = %q, want the full line when there is no limit", got)
	}
}

func TestLineForPlainShapeKeepsAShortLineAsItIs(t *testing.T) {
	e := withLabel(t, 10) // the plain line has 24 characters with no description and 24 + 3 + 39 with it
	if got := e.LineFor(DefaultOptions()); got != e.Line(ShapePlain, 40) || chars(got) != 66 {
		t.Fatalf("line = %q (%d characters), want the full plain line of 66", got, chars(got))
	}
}

func TestLineForPlainShapeShrinksAndDropsTheDescriptionAtTheSameRoomRuleAsTheLinkShape(t *testing.T) {
	o := DefaultOptions()
	// n = 93: the line with no description has 107 characters, so 10 remain for the description.
	if got := withLabel(t, 93).LineFor(o); chars(got) > DefaultMaxLine || !strings.Contains(got, " — ") {
		t.Fatalf("line = %q (%d characters): want a description of 10 characters", got, chars(got))
	}
	// n = 94: 9 remain, so the line is the file name only.
	e := withLabel(t, 94)
	if got := e.LineFor(o); got != e.Line(ShapePlain, 0) || strings.Contains(got, " — ") {
		t.Fatalf("line = %q, want the file name only", got)
	}
	for n := 1; n <= 106; n++ { // 106: the plain line alone has 120 characters
		if got := withLabel(t, n).LineFor(o); chars(got) > DefaultMaxLine {
			t.Fatalf("name of %d characters: line has %d characters, the limit is %d", n, chars(got), DefaultMaxLine)
		}
	}
}

func TestDefaultMaxLineMatchesTheBudgetAndTheOptions(t *testing.T) {
	if DefaultMaxLine != 120 || DefaultMaxLine != DefaultBudget().MaxLineChars || DefaultOptions().MaxLine != DefaultMaxLine || MinHookChars != 10 {
		t.Fatal("the line limit of the options, the budget and the constant must be the same, and the minimum hook 10")
	}
}
