package kanban

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Doc shape rules (CD-GROOMING-DET-DOC-CHECK). The vault doc of a card is its spec. These rules check that the doc has
// the shape of a spec: a size, five headings, a numbered Operation and no code. The definitions are in
// 11-Domain-Reference/CD-GROOMING-DET-DOC-CHECK-spec.md. A change of a limit is a code change.
const (
	// DocMaxChars is the most runes in the vault doc of a card.
	DocMaxChars = 6000
	// DocMinOperationSteps is the least numbered steps in the section Operation.
	DocMinOperationSteps = 2
	docOperationHeading  = "Operation"
)

// DocRequiredHeadings are the headings of a spec doc, in the fixed order of their orders.
var DocRequiredHeadings = []string{"Problem", "Value", docOperationHeading, "Boundaries", "Deliveries"}

// DocRefApplies reports whether the doc check reads the doc at ref. A ref that is empty or has no .md ending is left to
// the sufficiency orders (SufficiencyOrders).
func DocRefApplies(ref string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(ref)), ".md")
}

// DocShapeOrders gives the orders for the vault doc at ref, whose text is text. found is false when the doc does not
// exist: then the only order is the missing doc order. The other orders come in this fixed order: the size, the missing
// headings, the Operation steps, the code and the list of deliveries. A rule that fails does not stop another. Each
// order is one sentence of at most 20 words. It is a pure function: no I/O and no model.
func DocShapeOrders(ref, text string, found bool) []string {
	if !DocRefApplies(ref) {
		return nil
	}
	if !found {
		return []string{fmt.Sprintf("The doc `%s` does not exist: create it or fix the ref.", strings.TrimSpace(ref))}
	}
	var orders []string
	if n := utf8.RuneCountInString(text); n > DocMaxChars {
		orders = append(orders, fmt.Sprintf("The doc has %s characters, over the limit of %s: split the card into an epic.",
			groupThousands(n), groupThousands(DocMaxChars)))
	}
	scan := scanDoc(text)
	for _, name := range DocRequiredHeadings {
		if scan.find(name) < 0 {
			orders = append(orders, fmt.Sprintf("The doc has no section %s: add a heading with that name.", name))
		}
	}
	if steps, ok := scan.operationSteps(); ok && steps < DocMinOperationSteps {
		orders = append(orders, fmt.Sprintf("The section Operation has %d numbered steps, under the minimum of %d: write the steps as a numbered list.",
			steps, DocMinOperationSteps))
	}
	if scan.fenceLine > 0 {
		orders = append(orders, fmt.Sprintf("The doc has a fenced code block at line %d: remove it, because the spec has no code.", scan.fenceLine))
	}
	// CD-GROOMING-DET-DELIVERY-DECOMPOSE: the orders for the list of deliveries come last.
	return append(orders, scan.deliveryOrders()...)
}

type docHeading struct {
	name string
	line int // index in lines
}

// docScan is one pass over a doc. A line of the frontmatter or of a fenced block is never a heading or a step.
type docScan struct {
	lines     []string
	inCode    []bool
	headings  []docHeading
	fenceLine int // line number (from 1) of the first fence, 0 when the doc has none
}

func scanDoc(text string) docScan {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	s := docScan{lines: lines, inCode: make([]bool, len(lines))}
	var fenceChar byte
	fenceLen := 0
	for i := frontmatterEnd(lines); i < len(lines); i++ {
		t := strings.TrimLeft(lines[i], " \t")
		if fenceLen > 0 {
			s.inCode[i] = true
			if fenceCloses(t, fenceChar, fenceLen) {
				fenceLen = 0
			}
			continue
		}
		if c, n := fenceOpens(t); n > 0 {
			fenceChar, fenceLen = c, n
			s.inCode[i] = true
			if s.fenceLine == 0 {
				s.fenceLine = i + 1
			}
			continue
		}
		if name, ok := headingName(lines[i]); ok {
			s.headings = append(s.headings, docHeading{name: name, line: i})
		}
	}
	return s
}

// find returns the index in headings of the first heading with the name, ignoring case, or -1.
func (s docScan) find(name string) int {
	for k, h := range s.headings {
		if strings.EqualFold(h.name, name) {
			return k
		}
	}
	return -1
}

// operationSteps counts the numbered steps of the section Operation. The section runs to the next heading of any level.
// ok is false when the doc has no such heading: the missing heading has its own order.
func (s docScan) operationSteps() (steps int, ok bool) {
	k := s.find(docOperationHeading)
	if k < 0 {
		return 0, false
	}
	end := s.sectionEnd(k)
	for i := s.headings[k].line + 1; i < end; i++ {
		if !s.inCode[i] && isNumberedStep(s.lines[i]) {
			steps++
		}
	}
	return steps, true
}

// sectionEnd returns the index in lines where the section of the heading k stops: the next heading of any level, or the
// end of the doc.
func (s docScan) sectionEnd(k int) int {
	end := len(s.lines)
	if k+1 < len(s.headings) {
		end = s.headings[k+1].line
	}
	return end
}

// frontmatterEnd returns the index of the first line after the frontmatter, or 0 when the doc has none. The frontmatter
// opens on line 1 with --- and ends on the next line that is --- or ... A doc that never closes it has no frontmatter.
func frontmatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return 0
	}
	for j := 1; j < len(lines); j++ {
		if t := strings.TrimRight(lines[j], " \t"); t == "---" || t == "..." {
			return j + 1
		}
	}
	return 0
}

// headingName returns the name of a heading line: 1 to 6 # characters and a space, then the text without the spaces at
// the ends.
func headingName(line string) (string, bool) {
	hashes := 0
	for hashes < len(line) && line[hashes] == '#' {
		hashes++
	}
	if hashes < 1 || hashes > 6 || hashes >= len(line) || line[hashes] != ' ' {
		return "", false
	}
	return strings.TrimSpace(line[hashes+1:]), true
}

// fenceOpens returns the fence character and its length for a line (without its leading spaces) that opens a fenced
// block: three or more backticks or tildes. The length is 0 for any other line.
func fenceOpens(t string) (byte, int) {
	if !strings.HasPrefix(t, "```") && !strings.HasPrefix(t, "~~~") {
		return 0, 0
	}
	return t[0], fenceRun(t, t[0])
}

// fenceCloses reports whether the line closes a fence of the character c and the length n: at least n of c, and nothing else.
func fenceCloses(t string, c byte, n int) bool {
	return fenceRun(t, c) >= n && strings.TrimSpace(strings.TrimLeft(t, string(c))) == ""
}

func fenceRun(t string, c byte) int {
	n := 0
	for n < len(t) && t[n] == c {
		n++
	}
	return n
}

// isNumberedStep reports whether the line starts, after optional spaces, with digits, a dot or a bracket, and a space.
func isNumberedStep(line string) bool {
	t := strings.TrimLeft(line, " \t")
	digits := 0
	for digits < len(t) && t[digits] >= '0' && t[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits+1 >= len(t) || (t[digits] != '.' && t[digits] != ')') {
		return false
	}
	return t[digits+1] == ' ' || t[digits+1] == '\t'
}
