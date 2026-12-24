package support_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/infra/docsummary/support"
)

// longSentence is a statement of n words with no Portuguese marker. A statement has a limit of 25 words.
func longSentence(word string, n int) string {
	return strings.TrimSpace(strings.Repeat(word+" ", n-1)+word) + "."
}

func TestNewSteStyleCheckerReturnsAStyleChecker(t *testing.T) {
	var checker ds.StyleChecker = support.NewSteStyleChecker()
	if checker == nil {
		t.Fatal("NewSteStyleChecker returned nil")
	}
}

func TestCheckCleanShortEnglishHasNoViolations(t *testing.T) {
	got := support.NewSteStyleChecker().Check("The file lists three sections. Read the first section.")
	if !got.OK() || got.Violations != 0 || len(got.Examples) != 0 {
		t.Fatalf("clean text: got %+v, want 0 violations and no example", got)
	}
}

func TestCheckReportsASentenceOverTheLimit(t *testing.T) {
	long := longSentence("word", 26)
	got := support.NewSteStyleChecker().Check("The file is short. " + long + " The end is short.")
	if got.OK() || got.Violations != 1 {
		t.Fatalf("long sentence: got %+v, want 1 violation", got)
	}
	if len(got.Examples) != 1 || got.Examples[0] != long {
		t.Fatalf("long sentence: examples %q, want [%q]", got.Examples, long)
	}
}

func TestCheckAcceptsASentenceAtTheLimit(t *testing.T) {
	if got := support.NewSteStyleChecker().Check(longSentence("word", 25)); !got.OK() {
		t.Fatalf("25 words: got %+v, want no violation", got)
	}
}

func TestCheckReportsPortuguese(t *testing.T) {
	cases := map[string]string{
		"diacritic":       "O arquivo não está pronto.",
		"marker words":    "Voce deve ler o arquivo.",
		"second sentence": "The file is ready. O erro ocorreu sem falha.",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			got := support.NewSteStyleChecker().Check(text)
			if got.OK() || got.Violations != 1 || len(got.Examples) != 1 {
				t.Fatalf("Portuguese %q: got %+v, want 1 violation and 1 example", text, got)
			}
		})
	}
}

func TestCheckCountsASentenceOnceWhenTwoRulesBreak(t *testing.T) {
	// 40 words and Portuguese diacritics: the lint reports two reasons for one sentence.
	got := support.NewSteStyleChecker().Check(longSentence("ação", 40))
	if got.Violations != 1 || len(got.Examples) != 1 {
		t.Fatalf("two reasons, one sentence: got %+v, want 1 violation and 1 example", got)
	}
}

func TestCheckKeepsAtMostThreeExamplesOfAtMost160Characters(t *testing.T) {
	var parts []string
	for i := 0; i < 5; i++ {
		parts = append(parts, longSentence("lengthy", 40))
	}
	got := support.NewSteStyleChecker().Check(strings.Join(parts, " "))
	if got.Violations != 5 {
		t.Fatalf("violations: got %d, want 5", got.Violations)
	}
	if len(got.Examples) != 3 {
		t.Fatalf("examples: got %d, want 3", len(got.Examples))
	}
	for i, e := range got.Examples {
		if n := utf8.RuneCountInString(e); n != 160 {
			t.Errorf("example %d has %d characters, want 160", i, n)
		}
	}
}

func TestCheckKeepsAShortExampleWhole(t *testing.T) {
	short := longSentence("w", 26)
	got := support.NewSteStyleChecker().Check(short)
	if len(got.Examples) != 1 || got.Examples[0] != short {
		t.Fatalf("short example: got %q, want [%q]", got.Examples, short)
	}
}

func TestCheckKeepsAMultiByteExampleWhole(t *testing.T) {
	// 104 characters but 182 bytes: a limit in bytes would cut it, a limit in characters does not.
	text := longSentence("ããã", 26)
	got := support.NewSteStyleChecker().Check(text)
	if len(got.Examples) != 1 || got.Examples[0] != text {
		t.Fatalf("multi-byte example: got %q, want [%q]", got.Examples, text)
	}
}

func TestCheckCutsAtACharacterBoundary(t *testing.T) {
	// The word ação has 4 characters and 5 bytes. A cut by bytes would split one.
	got := support.NewSteStyleChecker().Check(longSentence("ação", 40))
	if len(got.Examples) != 1 {
		t.Fatalf("examples: got %q, want 1", got.Examples)
	}
	e := got.Examples[0]
	if !utf8.ValidString(e) || utf8.RuneCountInString(e) != 160 {
		t.Fatalf("example is valid UTF-8 %v with %d characters, want valid and 160", utf8.ValidString(e), utf8.RuneCountInString(e))
	}
}

func TestCheckHandlesEmptyText(t *testing.T) {
	checker := support.NewSteStyleChecker()
	for _, text := range []string{"", "   \n\t ", "```\ncode only\n```"} {
		if got := checker.Check(text); !got.OK() || len(got.Examples) != 0 {
			t.Errorf("text %q: got %+v, want a clean report", text, got)
		}
	}
}
