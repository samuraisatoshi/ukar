package kanban_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// CD-GROOMING-DET-DOC-CHECK, task T07: the orders for the shape of the vault doc.

const docRef = "11-Domain-Reference/CD-X-spec.md"

// docParts are the sections of a valid doc. docWithout builds a doc from them: a frontmatter, a title, and the
// sections that are not skipped.
var docParts = map[string]string{
	"Problem":    "## Problem\nA text.\n\n",
	"Value":      "## Value\nA text.\n\n",
	"Operation":  "## Operation\n1. Do one thing.\n2. Do another thing.\n\n",
	"Boundaries": "## Boundaries\n- A limit.\n\n",
	"Deliveries": "## Deliveries\n1. Add the code.\n",
}

const docHead = "---\ncard: CD-X\n---\n# Title\n\n"

func docWithout(skip ...string) string {
	var b strings.Builder
	b.WriteString(docHead)
	for _, name := range kanban.DocRequiredHeadings {
		keep := true
		for _, s := range skip {
			if s == name {
				keep = false
			}
		}
		if keep {
			b.WriteString(docParts[name])
		}
	}
	return b.String()
}

// docOfRunes pads the valid doc at its end with the filler, up to n runes.
func docOfRunes(t *testing.T, n int, filler string) string {
	t.Helper()
	base := docWithout()
	have := utf8.RuneCountInString(base)
	if n < have {
		t.Fatalf("a valid doc has %d runes, more than %d", have, n)
	}
	return base + strings.Repeat(filler, n-have)
}

// padTo pads the text at its end with x, up to n runes.
func padTo(t *testing.T, text string, n int) string {
	t.Helper()
	have := utf8.RuneCountInString(text)
	if n < have {
		t.Fatalf("the text has %d runes, more than %d", have, n)
	}
	return text + strings.Repeat("x", n-have)
}

// lineAfter is the line number (from 1) of the line that follows the text.
func lineAfter(text string) int { return strings.Count(text, "\n") + 1 }

func missingHeading(name string) string {
	return fmt.Sprintf("The doc has no section %s: add a heading with that name.", name)
}

func stepsOrder(n int) string {
	return fmt.Sprintf("The section Operation has %d numbered steps, under the minimum of 2: write the steps as a numbered list.", n)
}

func fenceOrder(line int) string {
	return fmt.Sprintf("The doc has a fenced code block at line %d: remove it, because the spec has no code.", line)
}

func sizeOrder(chars string) string {
	return fmt.Sprintf("The doc has %s characters, over the limit of 6,000: split the card into an epic.", chars)
}

func requireOrders(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orders = %q, want %q", got, want)
	}
}

func TestDocShapeOrders_ValidDocHasNoOrder(t *testing.T) {
	t.Parallel()
	requireOrders(t, kanban.DocShapeOrders(docRef, docWithout(), true), nil)
	// The first heading of the doc can be a required one: no title before it.
	requireOrders(t, kanban.DocShapeOrders(docRef, strings.Replace(docWithout(), "# Title\n\n", "", 1), true), nil)
}

func TestDocShapeOrders_RefThatDoesNotApplyGivesNoOrder(t *testing.T) {
	t.Parallel()
	for _, ref := range []string{"", "   ", "notes.txt", "dir/doc", "dir/doc.md.bak", "md"} {
		if kanban.DocRefApplies(ref) {
			t.Errorf("DocRefApplies(%q) = true", ref)
		}
		requireOrders(t, kanban.DocShapeOrders(ref, "", false), nil)
		requireOrders(t, kanban.DocShapeOrders(ref, docHead, true), nil)
	}
	for _, ref := range []string{"a.md", " a.md ", "A.MD", "dir/a.Md"} {
		if !kanban.DocRefApplies(ref) {
			t.Errorf("DocRefApplies(%q) = false", ref)
		}
	}
}

func TestDocShapeOrders_MissingDocGivesOnlyTheMissingDocOrder(t *testing.T) {
	t.Parallel()
	want := []string{"The doc `11-Domain-Reference/CD-X-spec.md` does not exist: create it or fix the ref."}
	for _, text := range []string{"", docWithout("Problem"), strings.Repeat("x", 7000) + "\n```\n"} {
		requireOrders(t, kanban.DocShapeOrders(docRef, text, false), want)
	}
	requireOrders(t, kanban.DocShapeOrders("  "+docRef+"\t", "", false), want)
}

func TestDocShapeOrders_SizeCountsRunesNotBytes(t *testing.T) {
	t.Parallel()
	for _, filler := range []string{"x", "é", "漢", "😀"} {
		for _, n := range []int{5999, 6000} {
			requireOrders(t, kanban.DocShapeOrders(docRef, docOfRunes(t, n, filler), true), nil)
		}
		requireOrders(t, kanban.DocShapeOrders(docRef, docOfRunes(t, 6001, filler), true), []string{sizeOrder("6,001")})
	}
	requireOrders(t, kanban.DocShapeOrders(docRef, docOfRunes(t, 12345, "x"), true), []string{sizeOrder("12,345")})
}

func TestDocShapeOrders_EachMissingHeadingGivesItsOrder(t *testing.T) {
	t.Parallel()
	for _, name := range kanban.DocRequiredHeadings {
		requireOrders(t, kanban.DocShapeOrders(docRef, docWithout(name), true), []string{missingHeading(name)})
	}
	var want []string
	for _, name := range kanban.DocRequiredHeadings {
		want = append(want, missingHeading(name))
	}
	requireOrders(t, kanban.DocShapeOrders(docRef, docHead, true), want)
}

func TestDocShapeOrders_HeadingMatch(t *testing.T) {
	t.Parallel()
	valid := docWithout()
	cases := []struct {
		name string
		doc  string
		want []string
	}{
		{"lower case", strings.Replace(valid, "## Problem", "## problem", 1), nil},
		{"upper case", strings.Replace(valid, "## Value", "## VALUE", 1), nil},
		{"level 1", strings.Replace(valid, "## Boundaries", "# Boundaries", 1), nil},
		{"level 6", strings.Replace(valid, "## Deliveries", "###### Deliveries", 1), nil},
		{"spaces at the ends", strings.Replace(valid, "## Problem", "##   Problem   ", 1), nil},
		{"no space after the hashes", strings.Replace(valid, "## Problem", "##Problem", 1), []string{missingHeading("Problem")}},
		{"seven hashes", strings.Replace(valid, "## Problem", "####### Problem", 1), []string{missingHeading("Problem")}},
		{"a space before the hashes", strings.Replace(valid, "## Problem", " ## Problem", 1), []string{missingHeading("Problem")}},
		{"a longer name", strings.Replace(valid, "## Problem", "## Problems", 1), []string{missingHeading("Problem")}},
		{"a name with more words", strings.Replace(valid, "## Problem", "## Problem statement", 1), []string{missingHeading("Problem")}},
		{"another language", strings.Replace(valid, "## Problem", "## Problema", 1), []string{missingHeading("Problem")}},
		{"closing hashes are part of the name", strings.Replace(valid, "## Problem", "## Problem ##", 1), []string{missingHeading("Problem")}},
		{"a heading mark alone", strings.Replace(valid, "A text.\n", "A text.\n##\n#\n", 1), nil},
		{"a tab after the hashes", strings.Replace(valid, "## Problem", "##\tProblem", 1), []string{missingHeading("Problem")}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireOrders(t, kanban.DocShapeOrders(docRef, tc.doc, true), tc.want)
		})
	}
}

func TestDocShapeOrders_HeadingInAFenceOrInTheFrontmatterDoesNotCount(t *testing.T) {
	t.Parallel()
	base := docWithout("Problem")
	requireOrders(t, kanban.DocShapeOrders(docRef, base+"~~~\n## Problem\n~~~\n", true),
		[]string{missingHeading("Problem"), fenceOrder(lineAfter(base))})
	// A fence of 4 is not closed by a line of 3: the heading stays in the code.
	requireOrders(t, kanban.DocShapeOrders(docRef, base+"````\n```\n## Problem\n````\n", true),
		[]string{missingHeading("Problem"), fenceOrder(lineAfter(base))})
	inFront := strings.Replace(base, "card: CD-X\n", "card: CD-X\n# Problem\n", 1)
	requireOrders(t, kanban.DocShapeOrders(docRef, inFront, true), []string{missingHeading("Problem")})
	dots := strings.Replace(inFront, "---\n# Title", "...\n# Title", 1)
	requireOrders(t, kanban.DocShapeOrders(docRef, dots, true), []string{missingHeading("Problem")})
	crlf := strings.ReplaceAll(inFront, "\n", "\r\n")
	requireOrders(t, kanban.DocShapeOrders(docRef, crlf, true), []string{missingHeading("Problem")})
	// A closing line with text does not close the fence: the heading stays in the code.
	requireOrders(t, kanban.DocShapeOrders(docRef, base+"```\n``` text\n## Problem\n```\n", true),
		[]string{missingHeading("Problem"), fenceOrder(lineAfter(base))})
}

func TestDocShapeOrders_FrontmatterThatNeverClosesIsNoFrontmatter(t *testing.T) {
	t.Parallel()
	open := strings.Replace(docWithout(), "card: CD-X\n---\n", "card: CD-X\n", 1)
	if !strings.HasPrefix(open, "---\ncard: CD-X\n# Title") {
		t.Fatalf("the test doc is wrong: %q", open)
	}
	requireOrders(t, kanban.DocShapeOrders(docRef, open, true), nil)
}

func TestDocShapeOrders_ADocWithNoFrontmatterMayHaveARuleLine(t *testing.T) {
	t.Parallel()
	doc := "# Title\n\n" + docParts["Problem"] + "---\n" + docParts["Value"] + docParts["Operation"] + docParts["Boundaries"] +
		docParts["Deliveries"]
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), nil)
}

func TestDocShapeOrders_FrontmatterMarkersMayHaveTrailingSpaces(t *testing.T) {
	t.Parallel()
	doc := "--- \ncard: CD-X\n# Problem\n---\t\n# Title\n\n" + strings.Replace(docWithout("Problem"), docHead, "", 1)
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), []string{missingHeading("Problem")})
}

func TestDocShapeOrders_FirstHeadingOfTheSameNameCounts(t *testing.T) {
	t.Parallel()
	doc := docHead + "## Operation\nNo steps here.\n\n" + docParts["Problem"] + docParts["Value"] + docParts["Operation"] +
		docParts["Boundaries"] + docParts["Deliveries"]
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), []string{stepsOrder(0)})
}

func TestDocShapeOrders_OperationSteps(t *testing.T) {
	t.Parallel()
	withOp := func(body string) string {
		return strings.Replace(docWithout(), docParts["Operation"], "## Operation\n"+body+"\n\n", 1)
	}
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"no step", "Do it.", []string{stepsOrder(0)}},
		{"empty section", "", []string{stepsOrder(0)}},
		{"one step", "1. Do it.", []string{stepsOrder(1)}},
		{"two steps", "1. A.\n2. B.", nil},
		{"brackets", "1) A.\n2) B.", nil},
		{"mixed markers", "1. A.\n2) B.", nil},
		{"spaces and a tab before the number", "   1. A.\n\t2. B.", nil},
		{"a tab after the dot", "1.\tA.\n2.\tB.", nil},
		{"two digits", "10. A.\n11. B.", nil},
		{"a nested step counts", "1. A.\n   1. B.", nil},
		{"a decimal is not a step", "3.14 is pi.\n2.5 is not a step.", []string{stepsOrder(0)}},
		{"no space after the dot", "1.A\n2.B", []string{stepsOrder(0)}},
		{"a marker alone", "1.\n2.", []string{stepsOrder(0)}},
		{"a bullet is not a step", "- A.\n- B.", []string{stepsOrder(0)}},
		{"letters are not digits", "a. A.\nb. B.", []string{stepsOrder(0)}},
		{"a marker with no digits", ".  A.\n) B.", []string{stepsOrder(0)}},
		{"steps after the next heading do not count", "1. A.\n### Detail\n2. B.\n3. C.", []string{stepsOrder(1)}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireOrders(t, kanban.DocShapeOrders(docRef, withOp(tc.body), true), tc.want)
		})
	}
}

func TestDocShapeOrders_StepsInAFenceDoNotCount(t *testing.T) {
	t.Parallel()
	prefix := docHead + docParts["Problem"] + docParts["Value"] + "## Operation\n1. A.\n"
	doc := prefix + "```\n2. B.\n3. C.\n```\n\n" + docParts["Boundaries"] + docParts["Deliveries"]
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), []string{stepsOrder(1), fenceOrder(lineAfter(prefix))})
}

func TestDocShapeOrders_FencedCodeBlock(t *testing.T) {
	t.Parallel()
	base := docWithout()
	line := lineAfter(base)
	for name, tail := range map[string]string{
		"backticks":                 "```\ncode\n```\n",
		"backticks with a language": "```go\ncode\n```\n",
		"tildes":                    "~~~\ncode\n~~~\n",
		"spaces before":             "   ```\ncode\n   ```\n",
		"a tab before":              "\t```\ncode\n```\n",
		"never closed":              "```\ncode\n",
		"closing line has text":     "```\ncode\n``` text\n",
		"a longer fence":            "````\n```\ncode\n````\n",
		"four tildes":               "~~~~\ncode\n~~~~\n",
	} {
		if got := kanban.DocShapeOrders(docRef, base+tail, true); !reflect.DeepEqual(got, []string{fenceOrder(line)}) {
			t.Errorf("%s: orders = %q, want one fence order at line %d", name, got, line)
		}
	}
	for _, tail := range []string{"Use ``` in a text.\n", "``code``\n", "~~\n", "a ~~~ b\n", "`code`\n"} {
		requireOrders(t, kanban.DocShapeOrders(docRef, base+tail, true), nil)
	}
	inFront := strings.Replace(base, "card: CD-X\n", "card: CD-X\n```\n", 1)
	requireOrders(t, kanban.DocShapeOrders(docRef, inFront, true), nil)
	// The order names the first fence.
	twoFences := base + "```\ncode\n```\n\ntext\n~~~\nmore\n~~~\n"
	requireOrders(t, kanban.DocShapeOrders(docRef, twoFences, true), []string{fenceOrder(line)})
}

func TestDocShapeOrders_RulesDoNotStopEachOtherAndComeInFixedOrder(t *testing.T) {
	t.Parallel()
	before := strings.Replace(docWithout("Value"), docParts["Operation"], "## Operation\n1. Only one.\n\n", 1)
	doc := padTo(t, before+"```\ncode\n```\n", 7000)
	want := []string{sizeOrder("7,000"), missingHeading("Value"), stepsOrder(1), fenceOrder(lineAfter(before))}
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), want)
}

func TestDocShapeOrders_LineEndings(t *testing.T) {
	t.Parallel()
	bad := strings.Replace(docWithout("Value"), docParts["Operation"], "## Operation\n1. Only one.\n\n", 1) + "```\ncode\n```\n"
	lf := kanban.DocShapeOrders(docRef, bad, true)
	if len(lf) != 3 {
		t.Fatalf("orders = %q, want 3", lf)
	}
	requireOrders(t, kanban.DocShapeOrders(docRef, strings.ReplaceAll(bad, "\n", "\r\n"), true), lf)
	requireOrders(t, kanban.DocShapeOrders(docRef, strings.ReplaceAll(docWithout(), "\n", "\r\n"), true), nil)
}

func TestDocShapeOrders_IsPure(t *testing.T) {
	t.Parallel()
	doc := padTo(t, docHead+"## Operation\nNo steps.\n```\ncode\n```\n", 7000)
	first := kanban.DocShapeOrders(docRef, doc, true)
	for i := 0; i < 3; i++ {
		requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), first)
	}
	if len(first) != 7 {
		t.Fatalf("orders = %q, want 7: the size, 4 headings, the steps and the code", first)
	}
}

// Each order is plain ASD-STE100: at most 20 words, and the strict lint gives no violation and no note.
func TestDocShapeOrders_EachOrderPassesTheStrictLint(t *testing.T) {
	t.Parallel()
	all := kanban.DocShapeOrders(docRef, padTo(t, docHead+"## Operation\nNo steps.\n```\ncode\n```\n", 12345), true)
	all = append(all, kanban.DocShapeOrders(docRef, "", false)...)
	all = append(all, kanban.DocShapeOrders("dir/my doc.md", "", false)...)
	if len(all) != 9 {
		t.Fatalf("orders = %q, want 9", all)
	}
	for _, order := range all {
		if n := ste.CountWords(order); n > 20 {
			t.Errorf("order has %d words, over 20: %q", n, order)
		}
		if r := ste.LintStrict(order, 20); !r.OK() || len(r.Notes) > 0 || len(r.Sentences) != 1 {
			t.Errorf("strict lint of %q: violations %v, notes %v, sentences %d", order, r.Violations, r.Notes, len(r.Sentences))
		}
	}
}
