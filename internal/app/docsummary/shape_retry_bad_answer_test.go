package docsummary

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// sameRequestParams says if two model requests differ only in the prompt.
func sameRequestParams(a, b ds.ModelRequest) bool {
	return a.Model() == b.Model() && a.System() == b.System() && a.Temperature() == b.Temperature() &&
		a.TopP() == b.TopP() && a.TopK() == b.TopK() && a.Seed() == b.Seed() && a.MaxTokens() == b.MaxTokens()
}

// reasonOf returns the reason that a retry prompt holds: the text between "Reason: " and the order to answer again.
func reasonOf(t *testing.T, prompt string) string {
	t.Helper()
	_, rest, ok := strings.Cut(prompt, "\nReason: ")
	if !ok {
		t.Fatalf("the prompt has no reason line: %q", prompt)
	}
	reason, _, ok := strings.Cut(rest, "\nAnswer again.")
	if !ok {
		t.Fatalf("the prompt has no order to answer again: %q", prompt)
	}
	return reason
}

func TestBadAnswerErrorMatchesBothSentinels(t *testing.T) {
	err := newBadAnswer("docsummary: x of ref:a", "reason %d", 3)
	for name, e := range map[string]error{"direct": err, "wrapped": fmt.Errorf("outer: %w", err)} {
		if !errors.Is(e, ds.ErrModelFailed) || !errors.Is(e, errBadAnswer) || errors.Is(e, ds.ErrInvalid) {
			t.Fatalf("%s: error = %v, want ErrModelFailed and errBadAnswer and not ErrInvalid", name, e)
		}
	}
	if want := "docsummary: x of ref:a: " + ds.ErrModelFailed.Error() + ": reason 3"; err.Error() != want {
		t.Fatalf("text = %q, want %q", err.Error(), want)
	}
}

func TestIsBadAnswer(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain error", errors.New("down"), false},
		{"model failed only", fmt.Errorf("%w: down", ds.ErrModelFailed), false},
		{"invalid", fmt.Errorf("%w: no", ds.ErrInvalid), false},
		{"bad answer", newBadAnswer("p", "r"), true},
		{"wrapped bad answer", fmt.Errorf("o: %w", newBadAnswer("p", "r")), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isBadAnswer(c.err); got != c.want {
				t.Fatalf("isBadAnswer(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

func TestBadReason(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"bad answer without the prefix", newBadAnswer("docsummary: x of ref:a", "the answer has %d sentences", 2), "the answer has 2 sentences"},
		{"wrapped bad answer", fmt.Errorf("o: %w", newBadAnswer("p", "why")), "why"},
		{"other error", errors.New("down"), "down"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := badReason(c.err); got != c.want {
				t.Fatalf("badReason(%v) = %q, want %q", c.err, got, c.want)
			}
		})
	}
}

func TestCutReason(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"only blanks", " \n\t ", ""},
		{"short", "abc", "abc"},
		{"lines and spaces become one space", "a\n b\t\tc  d", "a b c d"},
		{"300 characters stay", strings.Repeat("a", 300), strings.Repeat("a", 300)},
		{"301 characters are cut to 300", strings.Repeat("a", 301), strings.Repeat("a", 300)},
		{"no space at the end after the cut", strings.Repeat("a", 299) + " b", strings.Repeat("a", 299)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cutReason(c.in); got != c.want {
				t.Fatalf("cutReason = %q, want %q", got, c.want)
			}
		})
	}
}

func TestCutReasonCutsOnACharacterAndNotOnAByte(t *testing.T) {
	got := cutReason(strings.Repeat("é", 301))
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != shapeReasonMax || got != strings.Repeat("é", shapeReasonMax) {
		t.Fatalf("cutReason of 301 two byte characters has %d characters, valid UTF-8 %v: want %d", utf8.RuneCountInString(got), utf8.ValidString(got), shapeReasonMax)
	}
}

func TestShapeRetryNote(t *testing.T) {
	note := shapeRetryNote(strings.Repeat("x", 400))
	if want := "\n\nYour last answer was not valid.\nReason: " + strings.Repeat("x", 300) + "\nAnswer again."; !strings.HasPrefix(note, want) {
		t.Fatalf("note = %q, want it to start with the reason cut to 300 characters", note)
	}
	if strings.Contains(note, strings.Repeat("x", 301)) || !strings.HasSuffix(note, "Use the same JSON shape and no other text: ") {
		t.Fatalf("note = %q: want no more than 300 characters of the reason and the order for the same JSON shape", note)
	}
}
