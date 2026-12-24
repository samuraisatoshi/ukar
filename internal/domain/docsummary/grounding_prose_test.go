package docsummary

import (
	"reflect"
	"testing"
)

// Latin abbreviations of prose are not items, so a normal summary is not flagged for them.
func TestCheckGrounding_ProseAbbreviationsAreNotItems(t *testing.T) {
	for _, summary := range []string{
		"Use a cache, e.g. the memory cache.",
		"It names the limit, i.e. the budget.",
		"Read it with and/or without a filter.",
		"The value is n/a and the step runs w/o a model.",
	} {
		if got := CheckGrounding(summary, "plain text with no abbreviation"); !got.OK || len(got.Missing) != 0 {
			t.Errorf("%q must be grounded, got %+v", summary, got)
		}
	}
}

// The skip is for prose only: the same text in backticks is a real item, and a real invented item next to it is still flagged.
func TestCheckGrounding_BackticksAndNeighboursStillCount(t *testing.T) {
	got := CheckGrounding("Use `e.g` and invented_helper here, e.g. now.", "plain text")
	want := []string{"e.g", "invented_helper"}
	if !reflect.DeepEqual(got.Missing, want) {
		t.Fatalf("Missing = %v, want %v", got.Missing, want)
	}
}
