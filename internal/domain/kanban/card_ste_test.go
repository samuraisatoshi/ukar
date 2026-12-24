package kanban_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// CD-GROOMING-DET-STE-CHECK, task T02: the order function of the STE check.

// words is a sentence of n words with a full stop. The word "word" breaks no rule.
func words(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) + "." }

const quote5 = `"word word word word word"`

func TestSTEOrders_EachReasonHasItsTemplate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		text  string
		limit int
		want  []string
	}{
		{"too long", words(22), 20, []string{"Shorten the sentence that starts with " + quote5 + ". It has 22 words and the limit is 20."}},
		{"too long, limit 25", words(26), 25, []string{"Shorten the sentence that starts with " + quote5 + ". It has 26 words and the limit is 25."}},
		{"portuguese, named in full", "Não aceita saída.", 20, []string{`Write the sentence that starts with "Não aceita saída" in English.`}},
		{"portuguese, first 5 words", "O sistema não aceita a saída sem saldo.", 20, []string{`Write the sentence that starts with "O sistema não aceita a" in English.`}},
		{"paragraph", strings.Repeat("The card is ready. ", 7), 20, []string{`Split the paragraph that starts with "The card is ready". It has 7 sentences and the limit is 6.`}},
		{"contraction", "It doesn't read the card.", 20, []string{`Write the contraction in the sentence that starts with "It doesn't read the card" as full words.`}},
		{"form etc", "Use items such as a, b, etc.", 20, []string{`Replace the short form in the sentence that starts with "Use items such as a" with plain words.`}},
		{"form and/or", "The card has a doc and/or a link.", 20, []string{`Replace the short form in the sentence that starts with "The card has a doc" with plain words.`}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := kanban.STEOrders(tc.text, tc.limit); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("orders = %q, want %q", got, tc.want)
			}
		})
	}
}

// One sentence that breaks two rules gets two orders, in the fixed order of the reasons of the lint.
func TestSTEOrders_OneSentenceWithTwoReasonsGetsTwoOrdersInFixedOrder(t *testing.T) {
	t.Parallel()
	got := kanban.STEOrders("It doesn't "+words(22), 20)
	if len(got) != 2 || !strings.HasPrefix(got[0], "Shorten the sentence") || !strings.HasPrefix(got[1], "Write the contraction") {
		t.Fatalf("orders = %q, want the long sentence order, then the contraction order", got)
	}
}

func TestSTEOrders_NoOrderForACleanOrEmptyText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "   ", "The card is ready.", words(20), "A `code span with many many many many many many many many words` is one word."} {
		if got := kanban.STEOrders(text, 20); len(got) != 0 {
			t.Fatalf("text %q got orders %q", text, got)
		}
	}
}

// A text gets at most 5 orders. The orders after the fifth are counted in one more order.
func TestSTEOrders_AtMostFiveOrdersThenACount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ sentences, wantLen int }{{4, 4}, {5, 5}, {6, 6}, {8, 6}, {20, 6}} {
		got := kanban.STEOrders(strings.Repeat(words(22)+"\n\n", tc.sentences), 20)
		if len(got) != tc.wantLen {
			t.Fatalf("%d long sentences gave %d orders, want %d: %q", tc.sentences, len(got), tc.wantLen, got)
		}
		if tc.sentences > kanban.STEMaxOrdersPerText {
			want := fmt.Sprintf("The check does not show %d more items for this text: fix these first, then run it again.", tc.sentences-kanban.STEMaxOrdersPerText)
			if got[len(got)-1] != want {
				t.Fatalf("last order = %q, want %q", got[len(got)-1], want)
			}
			if strings.HasPrefix(got[kanban.STEMaxOrdersPerText-1], "The check") {
				t.Fatalf("the fifth order is the count: %q", got)
			}
		}
	}
}

// Each order has at most 20 words, with the longest quote of 5 words, and each order passes the lint it comes from.
func TestSTEOrders_EachOrderHasAtMost20Words(t *testing.T) {
	t.Parallel()
	texts := []string{
		words(40), "Não aceita saída.", strings.Repeat("The card is ready. ", 9), "It doesn't " + words(30),
		"Use items such as a, b, etc. and more words after the quote of the order.", strings.Repeat(words(22)+"\n\n", 9),
		"alpha-beta gamma-delta epsilon-zeta eta-theta iota-kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega alpha beta.",
	}
	for _, text := range texts {
		for _, o := range kanban.STEOrders(text, 20) {
			if n := ste.CountWords(o); n > 20 {
				t.Fatalf("order has %d words: %q", n, o)
			}
		}
	}
}

// The passive voice is a note: it is not an order and it never blocks.
func TestReviewSTE_PassiveVoiceIsANoteNotAnOrder(t *testing.T) {
	t.Parallel()
	r := kanban.ReviewSTE("The card is written by the team.", 20)
	if len(r.Orders) != 0 {
		t.Fatalf("a passive sentence got orders: %q", r.Orders)
	}
	want := []string{`The sentence that starts with "The card is written by" may be passive: write it in the active voice.`}
	if !reflect.DeepEqual(r.Notes, want) {
		t.Fatalf("notes = %q, want %q", r.Notes, want)
	}
	if n := ste.CountWords(r.Notes[0]); n > 20 {
		t.Fatalf("note has %d words", n)
	}
	// More than 5 notes are counted in one more note, as the orders are.
	many := kanban.ReviewSTE(strings.Repeat("The card is written by the team.\n\n", 7), 20)
	if len(many.Notes) != 6 || len(many.Orders) != 0 {
		t.Fatalf("7 passive sentences gave %d notes and %d orders", len(many.Notes), len(many.Orders))
	}
}

func TestReviewSTE_SameTextSameAnswer(t *testing.T) {
	t.Parallel()
	text := "It doesn't " + words(22) + "\n\nThe card is written by the team."
	a, b := kanban.ReviewSTE(text, 20), kanban.ReviewSTE(text, 20)
	if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(kanban.STEOrders(text, 20), a.Orders) {
		t.Fatalf("the answers differ: %v and %v", a, b)
	}
}

// A limit of 0 gives each sentence the limit of its kind: 25 for a statement and 20 for an instruction.
func TestReviewSTE_LimitZeroUsesTheLimitOfTheKind(t *testing.T) {
	t.Parallel()
	if got := kanban.STEOrders(words(25), 0); len(got) != 0 {
		t.Fatalf("a statement of 25 words got orders: %q", got)
	}
	if got := kanban.STEOrders(words(26), 0); len(got) != 1 || !strings.HasSuffix(got[0], "It has 26 words and the limit is 25.") {
		t.Fatalf("a statement of 26 words: %q", got)
	}
	instruction := "Use " + words(20) // 21 words
	if got := kanban.STEOrders(instruction, 0); len(got) != 1 || !strings.HasSuffix(got[0], "It has 21 words and the limit is 20.") {
		t.Fatalf("an instruction of 21 words: %q", got)
	}
}

func TestReviewCardSTE_LabelsAndLimitsOfTheDescriptionAndTheCriteria(t *testing.T) {
	t.Parallel()
	c := kanban.Card{
		Description: words(25) + "\n\nIt doesn't read.", // 25 words are allowed here
		Criteria: []kanban.Criterion{
			{Description: words(20)}, // allowed
			{Description: words(21)}, // over the limit of a criterion
			{Description: "The card is written by the team."},
		},
	}
	r := kanban.ReviewCardSTE(c)
	wantOrders := []string{
		`Description: Write the contraction in the sentence that starts with "It doesn't read" as full words.`,
		"Criterion 2: Shorten the sentence that starts with " + quote5 + ". It has 21 words and the limit is 20.",
	}
	wantNotes := []string{`Criterion 3: The sentence that starts with "The card is written by" may be passive: write it in the active voice.`}
	if !reflect.DeepEqual(r.Orders, wantOrders) || !reflect.DeepEqual(r.Notes, wantNotes) {
		t.Fatalf("orders = %q\nnotes = %q", r.Orders, r.Notes)
	}
	// 26 words in the description are over its limit of 25.
	if r := kanban.ReviewCardSTE(kanban.Card{Description: words(26)}); len(r.Orders) != 1 || !strings.HasPrefix(r.Orders[0], "Description: Shorten") {
		t.Fatalf("description of 26 words: %q", r.Orders)
	}
	if r := kanban.ReviewCardSTE(kanban.Card{}); len(r.Orders) != 0 || len(r.Notes) != 0 {
		t.Fatalf("an empty card got %v", r)
	}
}

// The title and the other fields are not checked.
func TestReviewCardSTE_OnlyTheDescriptionAndTheCriteria(t *testing.T) {
	t.Parallel()
	c := kanban.Card{Title: "It doesn't " + words(40), ScopeDoc: "x/Não aceita.md"}
	if r := kanban.ReviewCardSTE(c); len(r.Orders) != 0 {
		t.Fatalf("title or ref got orders: %q", r.Orders)
	}
}

func TestReviewDocSTE_LabelAndFrontmatter(t *testing.T) {
	t.Parallel()
	const ref = "11-Domain-Reference/x.md"
	front := "---\ntitle: " + words(40) + "\ntags: [a]\n---\n"
	if r := kanban.ReviewDocSTE(ref, front+"## Heading\n\nThe card is ready.\n"); len(r.Orders) != 0 || len(r.Notes) != 0 {
		t.Fatalf("the frontmatter was read as text: %v", r)
	}
	r := kanban.ReviewDocSTE(ref, front+words(30)+"\n")
	want := []string{"Doc " + ref + ": Shorten the sentence that starts with " + quote5 + ". It has 30 words and the limit is 25."}
	if !reflect.DeepEqual(r.Orders, want) {
		t.Fatalf("orders = %q, want %q", r.Orders, want)
	}
	// A text that starts with --- and has no closing line is text.
	if r := kanban.ReviewDocSTE(ref, "---\n"+words(30)); len(r.Orders) != 1 {
		t.Fatalf("an open frontmatter: %q", r.Orders)
	}
	// The frontmatter of a doc with Windows line ends is not text either.
	crlf := strings.ReplaceAll(front, "\n", "\r\n") + "## Heading\r\n\r\nThe card is ready.\r\n"
	if r := kanban.ReviewDocSTE(ref, crlf); len(r.Orders) != 0 {
		t.Fatalf("the frontmatter with CRLF was read as text: %q", r.Orders)
	}
	// Fenced code is not text.
	if r := kanban.ReviewDocSTE(ref, "```\n"+words(60)+"\n```\n"); len(r.Orders) != 0 {
		t.Fatalf("fenced code got orders: %q", r.Orders)
	}
	// Each sentence of the doc gets the limit of its kind: an instruction of 21 words is over, a statement of 25 is not.
	if r := kanban.ReviewDocSTE(ref, words(25)+"\n\nUse "+words(20)); len(r.Orders) != 1 || !strings.HasSuffix(r.Orders[0], "It has 21 words and the limit is 20.") {
		t.Fatalf("doc limits by kind: %q", r.Orders)
	}
}

// The order names the sentence and the paragraph that break the rule, not the first ones of the text.
func TestSTEOrders_TheOrderNamesTheSentenceAndTheParagraphThatBreakTheRule(t *testing.T) {
	t.Parallel()
	text := "The card is ready.\n\n" +
		"Alpha is here. Beta is here. Gamma is here. Delta is here. Epsilon is here. Zeta is here. Eta is here.\n\n" +
		"Omega " + words(21)
	want := []string{
		`Split the paragraph that starts with "Alpha is here". It has 7 sentences and the limit is 6.`,
		`Shorten the sentence that starts with "Omega word word word word". It has 22 words and the limit is 20.`,
	}
	if got := kanban.STEOrders(text, 20); !reflect.DeepEqual(got, want) {
		t.Fatalf("orders = %q, want %q", got, want)
	}
}

// The note names the passive sentence, not the first sentence of the text.
func TestReviewSTE_TheNoteNamesThePassiveSentence(t *testing.T) {
	t.Parallel()
	r := kanban.ReviewSTE("The card is ready.\n\nThe spec is written by the team.", 20)
	want := []string{`The sentence that starts with "The spec is written by" may be passive: write it in the active voice.`}
	if len(r.Orders) != 0 || !reflect.DeepEqual(r.Notes, want) {
		t.Fatalf("orders = %q, notes = %q, want the note %q", r.Orders, r.Notes, want)
	}
}
