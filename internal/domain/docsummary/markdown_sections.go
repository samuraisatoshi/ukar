package docsummary

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxHeadingLevel = 6
	frontMatterMark = "---"
	byteOrderMark   = "\xef\xbb\xbf"
)

// MarkdownExtractor is the SectionExtractor of Markdown sources.
type MarkdownExtractor struct{}

var _ SectionExtractor = MarkdownExtractor{}

// Supports is true for the Markdown kind only.
func (MarkdownExtractor) Supports(kind SourceKind) bool { return kind == KindMarkdown }

// Extract returns the sections of the text. An error is a scanner bug, see ExtractMarkdownSections.
func (MarkdownExtractor) Extract(text string) ([]Section, error) {
	return ExtractMarkdownSections(text)
}

type mdHeading struct {
	level int
	title string
	line  int
}

// ExtractMarkdownSections returns one section for each ATX heading, in document order.
// Setext headings (underline style) are not supported. An error means a bug in the scanner,
// because every range and title it builds is valid by construction; it never panics.
func ExtractMarkdownSections(text string) ([]Section, error) {
	lines := splitMarkdownLines(text)
	heads := scanMarkdownHeadings(lines)
	ends := markdownSectionEnds(heads, len(lines))
	out := make([]Section, 0, len(heads))
	for i, h := range heads {
		rng, err := NewRange(h.line, ends[i])
		if err != nil {
			return nil, fmt.Errorf("docsummary: markdown heading %q at line %d: %w", h.title, h.line, err)
		}
		sec, err := NewSection(h.title, rng)
		if err != nil {
			return nil, fmt.Errorf("docsummary: markdown heading %q at line %d: %w", h.title, h.line, err)
		}
		out = append(out, sec)
	}
	return out, nil
}

// splitMarkdownLines gives the same line count as Source.Lines: one trailing newline adds no line.
func splitMarkdownLines(text string) []string {
	text = strings.TrimPrefix(text, byteOrderMark)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// scanMarkdownHeadings skips the front matter and the fenced blocks, and keeps the 1-based line of each heading.
func scanMarkdownHeadings(lines []string) []mdHeading {
	var heads []mdHeading
	var open mdFence
	inFence := false
	for i := markdownFrontMatterEnd(lines); i < len(lines); i++ {
		line := lines[i]
		switch {
		case inFence:
			inFence = !open.closes(line)
		case openMdFence(line, &open):
			inFence = true
		default:
			if level, title, ok := parseATXHeading(line); ok {
				heads = append(heads, mdHeading{level: level, title: title, line: i + 1})
			}
		}
	}
	return heads
}

// markdownFrontMatterEnd returns the index of the first line after the front matter, or 0 when there is none.
// A block that line 1 opens and nothing closes is not front matter.
func markdownFrontMatterEnd(lines []string) int {
	if lines[0] != frontMatterMark {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == frontMatterMark {
			return i + 1
		}
	}
	return 0
}

// mdFence is an open fenced code block: the fence character and the length of its opening run.
type mdFence struct {
	char byte
	size int
}

func mdRunLength(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// openMdFence reports whether the line opens a fence and stores it in f.
// As in CommonMark, the info string of a backtick fence holds no backtick.
func openMdFence(line string, f *mdFence) bool {
	if line == "" || (line[0] != '`' && line[0] != '~') {
		return false
	}
	n := mdRunLength(line, line[0])
	if n < 3 || (line[0] == '`' && strings.Contains(line[n:], "`")) {
		return false
	}
	*f = mdFence{char: line[0], size: n}
	return true
}

// closes reports whether the line closes the fence: the same character, at least as long, and nothing after it.
func (f mdFence) closes(line string) bool {
	n := mdRunLength(line, f.char)
	return n >= f.size && strings.TrimSpace(line[n:]) == ""
}

// parseATXHeading reads a line of 1 to 6 '#', a space and a text. A heading with no text is not a heading.
func parseATXHeading(line string) (level int, title string, ok bool) {
	level = mdRunLength(line, '#')
	if level < 1 || level > maxHeadingLevel || level >= len(line) || line[level] != ' ' {
		return 0, "", false
	}
	title = cleanHeadingTitle(line[level+1:])
	return level, title, title != ""
}

// cleanHeadingTitle trims the text and removes a closing run of '#' that follows a space, so "C#" keeps its '#'.
// A title over MaxTitleRunes is cut, because NewSection rejects a longer one.
func cleanHeadingTitle(s string) string {
	s = strings.TrimSpace(s)
	if t := strings.TrimRight(s, "#"); t != s {
		switch {
		case t == "":
			s = ""
		case t[len(t)-1] == ' ' || t[len(t)-1] == '\t':
			s = strings.TrimSpace(t)
		}
	}
	if utf8.RuneCountInString(s) > MaxTitleRunes {
		s = strings.TrimSpace(string([]rune(s)[:MaxTitleRunes]))
	}
	return s
}

// markdownSectionEnds gives the last line of each section: the line before the next heading of the same
// or a higher level, or the last line of the text. A stack of open sections makes it one pass.
func markdownSectionEnds(heads []mdHeading, lastLine int) []int {
	ends := make([]int, len(heads))
	var open []int
	for i, h := range heads {
		for len(open) > 0 && heads[open[len(open)-1]].level >= h.level {
			ends[open[len(open)-1]] = h.line - 1
			open = open[:len(open)-1]
		}
		open = append(open, i)
	}
	for _, j := range open {
		ends[j] = lastLine
	}
	return ends
}
