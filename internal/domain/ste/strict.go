package ste

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The strict mode of the lint (card CD-GROOMING-DET-STE-CHECK). It checks the rules of Lint and three more rules:
// a paragraph of more than ParagraphLimit sentences, a contraction, and the forms etc, e.g., i.e. and and/or.
// Lint does not check the new rules, so its old callers give the same answers as before.
// The TypeScript twin is ukar-mcp/src/ste/strict.ts. Both pass testdata/strict_vectors.json.
const (
	ParagraphLimit    = 6
	ReasonParagraph   = "paragraph-too-long"
	ReasonContraction = "contraction"
	ReasonForm        = "forbidden-form"
	// NotePassive is the reason of a note. A note is advice: it never blocks.
	NotePassive = "passive"
)

// StrictReport is the result of LintStrict. Report.OK does not count the notes.
type StrictReport struct {
	Report
	Notes []Violation
}

// LintStrict checks each sentence of the text. A limit over 0 is the word limit of every sentence. A limit of 0 gives
// each sentence the limit of its kind. For one sentence the reasons come in a fixed order: too-long, portuguese,
// paragraph-too-long, contraction, forbidden-form. A paragraph is reported once, at its first sentence.
// The passive voice heuristic adds a note. The approved word list of ASD-STE100 is not checked.
func LintStrict(text string, limit int) StrictReport {
	var r StrictReport
	sentences, paras := parseText(text)
	countAt := map[int]int{}
	for _, p := range paras {
		countAt[p.start] = p.count
	}
	for i, s := range sentences {
		sen := Sentence{Text: s, Words: CountWords(s), Kind: KindOf(s)}
		r.Sentences = append(r.Sentences, sen)
		maxWords := limit
		if maxWords <= 0 {
			maxWords = LimitOf(sen.Kind)
		}
		add := func(reason string) { r.Violations = append(r.Violations, Violation{Index: i, Reason: reason}) }
		if sen.Words > maxWords {
			add(ReasonTooLong)
		}
		if IsPortuguese(s) {
			add(ReasonPortuguese)
		}
		if countAt[i] > ParagraphLimit {
			add(ReasonParagraph)
		}
		prose := codeSpan.ReplaceAllString(s, " ")
		if contraction.MatchString(prose) {
			add(ReasonContraction)
		}
		if hasForbiddenForm(prose) {
			add(ReasonForm)
		}
		if isPassive(prose) {
			r.Notes = append(r.Notes, Violation{Index: i, Reason: NotePassive})
		}
	}
	return r
}

// codeSpan is a span in backticks. The strict rules do not read it.
var codeSpan = regexp.MustCompile("`[^`]*`")

// contraction is a negative (n't), a form of be, have, will or would (re, ve, ll, d, m), or is (s) after a pronoun
// or a question word. A possessive (the card's text) is not a contraction.
var contraction = regexp.MustCompile(`(?i)\b[a-z]+n['’]t\b|\b[a-z]+['’](?:re|ve|ll|d|m)\b|\b(?:it|that|there|here|what|where|who|he|she|let|how|when|why)['’]s\b`)

const trimSet = ".,;:!?()[]{}\"'*_"

// words splits a sentence into lower case tokens with no punctuation at the ends.
func words(s string) []string {
	var out []string
	for _, tok := range strings.Fields(strings.ToLower(s)) {
		out = append(out, strings.Trim(tok, trimSet))
	}
	return out
}

func hasForbiddenForm(s string) bool {
	for _, t := range words(s) {
		if t == "etc" || t == "e.g" || t == "i.e" || strings.Contains(t, "and/or") {
			return true
		}
	}
	return false
}

var beForms = map[string]bool{"is": true, "are": true, "was": true, "were": true, "be": true, "been": true, "being": true}

var passiveAdverbs = map[string]bool{
	"not": true, "never": true, "also": true, "always": true, "only": true, "still": true, "already": true,
	"then": true, "now": true, "first": true, "later": true,
}

var irregularParticiples = map[string]bool{
	"made": true, "done": true, "shown": true, "given": true, "taken": true, "known": true, "written": true,
	"seen": true, "found": true, "built": true, "sent": true, "kept": true, "held": true, "put": true, "left": true,
	"chosen": true, "begun": true, "broken": true, "driven": true,
}

// notParticiples are words that end in ed and are not a past participle.
var notParticiples = map[string]bool{"need": true, "seed": true, "feed": true, "speed": true, "shed": true, "breed": true, "indeed": true}

// isPassive is a heuristic, not a grammar: a form of be, then one optional adverb, then a past participle.
func isPassive(s string) bool {
	toks := words(s)
	for i, t := range toks {
		if !beForms[t] {
			continue
		}
		j := i + 1
		if j < len(toks) && passiveAdverbs[toks[j]] {
			j++
		}
		if j < len(toks) && isParticiple(toks[j]) {
			return true
		}
	}
	return false
}

func isParticiple(w string) bool {
	if irregularParticiples[w] {
		return true
	}
	return utf8.RuneCountInString(w) > 3 && strings.HasSuffix(w, "ed") && !notParticiples[w]
}

// ParagraphCounts maps the index of the first sentence of each paragraph to the count of its sentences. A list item
// is not a paragraph. The order texts of card CD-GROOMING-DET-STE-CHECK use it to say how long a paragraph is.
func ParagraphCounts(text string) map[int]int {
	_, paras := parseText(text)
	out := make(map[int]int, len(paras))
	for _, p := range paras {
		out[p.start] = p.count
	}
	return out
}
