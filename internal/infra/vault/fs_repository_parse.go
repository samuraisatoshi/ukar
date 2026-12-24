package vault

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"gopkg.in/yaml.v3"
)

type parsedDoc struct {
	frontmatter map[string]any
	body        string // content after closing ---
}

func parseDocument(content string) parsedDoc {
	if !strings.HasPrefix(content, "---\n") {
		return parsedDoc{frontmatter: map[string]any{}, body: content}
	}
	rest := content[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return parsedDoc{frontmatter: map[string]any{}, body: content}
	}
	fmRaw := rest[:end]
	body := rest[end+5:] // skip "\n---\n"

	var fm map[string]any
	if err := yaml.Unmarshal([]byte(fmRaw), &fm); err != nil || fm == nil {
		fm = map[string]any{}
	}
	return parsedDoc{frontmatter: fm, body: body}
}

func renderDocument(fm map[string]any, body string) (string, error) {
	if len(fm) == 0 {
		return body, nil
	}
	fmBytes, err := yaml.Marshal(fm)
	if err != nil {
		return "", fmt.Errorf("vault: marshal frontmatter: %w", err)
	}
	return "---\n" + string(fmBytes) + "---\n" + body, nil
}

// ── Section helpers ───────────────────────────────────────────────────

type section struct {
	heading string
	level   int
	start   int // line index of heading
	end     int // exclusive line index where next same-or-higher heading begins
	lines   []string
}

func parseSections(lines []string) []section {
	headingRE := regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
	var sections []section
	for i, line := range lines {
		m := headingRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		sections = append(sections, section{
			heading: strings.TrimSpace(m[2]),
			level:   len(m[1]),
			start:   i,
		})
	}
	for i := range sections {
		if i+1 < len(sections) {
			sections[i].end = sections[i+1].start
		} else {
			sections[i].end = len(lines)
		}
		sections[i].lines = lines[sections[i].start:sections[i].end]
	}
	return sections
}

// findSection resolves a heading path like "Overview > Details".
func findSection(sections []section, headingPath string) *section {
	parts := strings.Split(headingPath, ">")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	var found *section
	for _, part := range parts {
		matched := false
		for i := range sections {
			if strings.EqualFold(sections[i].heading, part) {
				found = &sections[i]
				sections = parseSections(sections[i].lines[1:])
				matched = true
				break
			}
		}
		if !matched {
			return nil
		}
	}
	return found
}

func sectionContent(sec *section) string {
	if len(sec.lines) <= 1 {
		return ""
	}
	return strings.TrimSpace(strings.Join(sec.lines[1:], "\n"))
}

// ── Table helpers ─────────────────────────────────────────────────────

type tableBlock struct {
	startLine int // inclusive
	endLine   int // exclusive
}

var tableSepRE = regexp.MustCompile(`^\|[\s\-:|]+\|`)

func findTables(lines []string) []tableBlock {
	var tables []tableBlock
	i := 0
	for i < len(lines) {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
			i++
			continue
		}
		start := i
		i++
		if i >= len(lines) || !tableSepRE.MatchString(strings.TrimSpace(lines[i])) {
			continue
		}
		i++
		for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
			i++
		}
		tables = append(tables, tableBlock{startLine: start, endLine: i})
	}
	return tables
}

func parseTable(lines []string) vault.VaultTable {
	if len(lines) < 2 {
		return vault.VaultTable{}
	}
	headers := splitRow(lines[0])
	alignments := parseAlignments(lines[1], len(headers))
	var rows [][]string
	for _, line := range lines[2:] {
		rows = append(rows, splitRow(line))
	}
	return vault.VaultTable{Headers: headers, Alignments: alignments, Rows: rows}
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

func parseAlignments(sepLine string, count int) []string {
	cells := splitRow(sepLine)
	out := make([]string, count)
	for i := 0; i < count; i++ {
		cell := ""
		if i < len(cells) {
			cell = strings.TrimSpace(cells[i])
		}
		switch {
		case strings.HasPrefix(cell, ":") && strings.HasSuffix(cell, ":"):
			out[i] = "center"
		case strings.HasSuffix(cell, ":"):
			out[i] = "right"
		default:
			out[i] = "left"
		}
	}
	return out
}

func renderTable(t vault.VaultTable) []string {
	alignSep := func(a string) string {
		switch a {
		case "center":
			return ":---:"
		case "right":
			return "---:"
		default:
			return "---"
		}
	}
	var lines []string
	lines = append(lines, "| "+strings.Join(t.Headers, " | ")+" |")
	seps := make([]string, len(t.Alignments))
	for i, a := range t.Alignments {
		seps[i] = alignSep(a)
	}
	lines = append(lines, "| "+strings.Join(seps, " | ")+" |")
	for _, row := range t.Rows {
		lines = append(lines, "| "+strings.Join(row, " | ")+" |")
	}
	return lines
}
