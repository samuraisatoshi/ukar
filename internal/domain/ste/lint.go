// Package ste checks text against the sentence rules of ASD-STE100 as UKAR applies them
// (card CD-UKAR-STE100-DEFAULT). It is pure: no I/O and no dependency.
// The TypeScript twin is ukar-mcp/src/ste/lint.ts. Both pass testdata/vectors.json.
package ste

import (
	"strings"
	"unicode"
)

// Sentence limits in words: an instruction (procedure) and a statement (description).
const (
	ProcedureLimit   = 20
	DescriptionLimit = 25
)

// Violation reasons.
const (
	ReasonTooLong    = "too-long"
	ReasonPortuguese = "portuguese"
)

// Kind is the kind of a sentence: it gives an instruction, or it states a fact.
type Kind string

const (
	Procedure   Kind = "procedure"
	Description Kind = "description"
)

// Sentence is one sentence of a text with its word count and kind.
type Sentence struct {
	Text  string
	Words int
	Kind  Kind
}

// Violation is one broken rule of the sentence at Index.
type Violation struct {
	Index  int
	Reason string
}

// Report is the result of Lint.
type Report struct {
	Sentences  []Sentence
	Violations []Violation
}

// OK reports that no sentence breaks a rule.
func (r Report) OK() bool { return len(r.Violations) == 0 }

// Lint splits text into sentences and checks each one: the word limit of its kind, and Portuguese.
func Lint(text string) Report {
	var r Report
	for i, s := range Sentences(text) {
		sen := Sentence{Text: s, Words: CountWords(s), Kind: KindOf(s)}
		r.Sentences = append(r.Sentences, sen)
		if sen.Words > LimitOf(sen.Kind) {
			r.Violations = append(r.Violations, Violation{Index: i, Reason: ReasonTooLong})
		}
		if IsPortuguese(s) {
			r.Violations = append(r.Violations, Violation{Index: i, Reason: ReasonPortuguese})
		}
	}
	return r
}

// LimitOf returns the word limit of a kind.
func LimitOf(k Kind) int {
	if k == Procedure {
		return ProcedureLimit
	}
	return DescriptionLimit
}

const protectedSpace = "\u0001"

// protectSpans replaces the spaces inside a backtick span, so a code span is one word.
func protectSpans(line string) string {
	var b strings.Builder
	in := false
	for _, r := range line {
		switch {
		case r == '`':
			in = !in
			b.WriteRune(r)
		case in && (r == ' ' || r == '\t'):
			b.WriteString(protectedSpace)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func restoreSpans(s string) string { return strings.ReplaceAll(s, protectedSpace, " ") }

// CountWords counts the words of one sentence. The text is split on white space. A hyphenated word,
// an acronym, a path, a code identifier and a code span in backticks each count as one word.
func CountWords(s string) int {
	n := 0
	for _, tok := range strings.Fields(protectSpans(s)) {
		if strings.IndexFunc(tok, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			n++
		}
	}
	return n
}

// Sentences splits text into sentences. A sentence ends at . ! or ? followed by a space or a new line.
// A list item is one sentence. Fenced code, headings and table rows are skipped.
func Sentences(text string) []string {
	out, _ := parseText(text)
	return out
}

// paragraph is a run of prose lines: the index of its first sentence and its count of sentences.
// A list item is not a paragraph.
type paragraph struct{ start, count int }

// parseText splits text into sentences, and tells which sentences make a paragraph.
func parseText(text string) ([]string, []paragraph) {
	var out []string
	var paras []paragraph
	var para []string
	flush := func() {
		ss := splitParagraph(strings.Join(para, " "))
		if len(ss) > 0 {
			paras = append(paras, paragraph{start: len(out), count: len(ss)})
		}
		out = append(out, ss...)
		para = nil
	}
	inFence := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "```"):
			flush()
			inFence = !inFence
		case inFence:
		case line == "", strings.HasPrefix(line, "#"), strings.HasPrefix(line, "|"):
			flush()
		default:
			if item, ok := listItem(line); ok {
				flush()
				if hasWord(item) {
					out = append(out, item)
				}
			} else {
				para = append(para, protectSpans(line))
			}
		}
	}
	flush()
	return out, paras
}

func hasWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

// listItem returns the text of a list line (- * • or 1. 1)) and true, or false for other lines.
func listItem(line string) (string, bool) {
	for _, m := range []string{"- ", "* ", "• "} {
		if strings.HasPrefix(line, m) {
			return strings.TrimSpace(line[len(m):]), true
		}
	}
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(line) && (line[i] == '.' || line[i] == ')') && line[i+1] == ' ' {
		return strings.TrimSpace(line[i+2:]), true
	}
	return "", false
}

var abbreviations = map[string]bool{"e.g": true, "i.e": true, "etc": true, "vs": true, "cf": true, "approx": true}

func splitParagraph(p string) []string {
	var out []string
	var cur []string
	emit := func() {
		if len(cur) == 0 {
			return
		}
		if s := restoreSpans(strings.Join(cur, " ")); hasWord(s) {
			out = append(out, s)
		}
		cur = nil
	}
	for _, tok := range strings.Fields(p) {
		cur = append(cur, tok)
		if endsSentence(tok) {
			emit()
		}
	}
	emit()
	return out
}

func endsSentence(tok string) bool {
	t := strings.TrimRight(tok, ")\"'»]*_")
	if t == "" {
		return false
	}
	last := t[len(t)-1]
	if last != '.' && last != '!' && last != '?' {
		return false
	}
	if last == '.' {
		base := strings.ToLower(strings.TrimRight(t, "."))
		if abbreviations[base] {
			return false
		}
		if r := []rune(base); len(r) == 1 && unicode.IsLetter(r[0]) {
			return false
		}
	}
	return true
}

var imperatives = map[string]bool{
	"add": true, "always": true, "ask": true, "avoid": true, "call": true, "check": true, "close": true,
	"create": true, "do": true, "don't": true, "ensure": true, "find": true, "fix": true, "get": true,
	"keep": true, "list": true, "load": true, "make": true, "move": true, "never": true, "open": true,
	"pass": true, "prefer": true, "put": true, "read": true, "remove": true, "return": true, "run": true,
	"send": true, "set": true, "show": true, "start": true, "stop": true, "update": true, "use": true,
	"write": true,
}

// KindOf returns Procedure when the first word of the sentence is an imperative verb of the UKAR list,
// and Description otherwise. This is a heuristic: it reads no grammar.
func KindOf(s string) Kind {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return Description
	}
	w := strings.ToLower(strings.TrimFunc(fields[0], func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' }))
	if imperatives[w] {
		return Procedure
	}
	return Description
}

const portugueseDiacritics = "ãõçáéíóúâêôà"

var portugueseMarkers = map[string]bool{
	"não": true, "nao": true, "você": true, "voce": true, "uma": true, "são": true, "está": true, "também": true,
	"tambem": true, "ainda": true, "deve": true, "devem": true, "precisa": true, "porque": true, "quando": true,
	"onde": true, "erro": true, "erros": true, "falha": true, "arquivo": true, "arquivos": true, "sessao": true,
	"sessão": true, "ao": true, "aos": true, "pelo": true, "pela": true, "sem": true, "sobre": true, "entre": true,
	"para": true,
}

// IsPortuguese reports a Portuguese diacritic letter, or at least two distinct Portuguese marker words.
// The test is a lint, not a language detector.
func IsPortuguese(s string) bool {
	lower := strings.ToLower(s)
	if strings.ContainsAny(lower, portugueseDiacritics) {
		return true
	}
	seen := map[string]bool{}
	for _, tok := range strings.Fields(lower) {
		t := strings.TrimFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) })
		if portugueseMarkers[t] {
			seen[t] = true
		}
	}
	return len(seen) >= 2
}
