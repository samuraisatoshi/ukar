package docsummary

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// minItemLen is the shortest item that the grounding check looks at.
const minItemLen = 3

// trailingPunct is cut from the end of an item before the check.
const trailingPunct = ".,;:)"

// proseTokens look like items to rule b but are plain Latin abbreviations of prose, so a summary may use them freely.
// A backticked item is never skipped.
var proseTokens = map[string]struct{}{"e.g": {}, "i.e": {}, "and/or": {}, "w/o": {}, "n/a": {}}

// backtickItem is rule a: text inside backticks on one line.
var backtickItem = regexp.MustCompile("`([^`\\n]+)`")

// itemRules are the rules b to g in order. candidates resolves an overlap: the longer match wins, then the earlier rule.
var itemRules = []*regexp.Regexp{
	regexp.MustCompile(`\b[A-Za-z0-9]+(?:[_./][A-Za-z0-9]+)+\b`), // b: snake_case, dotted names, paths
	regexp.MustCompile(`\b[a-z]+[A-Z][A-Za-z0-9]*\b`),            // c: camelCase
	regexp.MustCompile(`\b[A-Z][a-z]+[A-Z][A-Za-z0-9]*\b`),       // d: PascalCase with an inner capital
	regexp.MustCompile(`\b[A-Z][A-Z0-9_]{2,}\b`),                 // e: UPPER_CASE
	regexp.MustCompile(`\b[A-Z]{2,}(?:-[A-Z0-9]+)*-\d+\b`),       // f: ids such as CD-123
	regexp.MustCompile(`\b\d[\d.,]*\d\b`),                        // g: numbers
}

// candidate is one match in the summary: its byte range, its rule (0 is backticks) and its raw text.
type candidate struct {
	start, end, rule int
	raw              string
}

// CheckGrounding reports the items of the summary that the source does not contain.
// It is pure: no I/O and no model. OK is true exactly when Missing is empty.
func CheckGrounding(summary, source string) Grounding {
	lowerSource := strings.ToLower(source)
	compactSource := stripSpace(lowerSource)
	missing := make([]string, 0)
	for _, item := range extractItems(summary) {
		if !foundIn(item, lowerSource, compactSource) {
			missing = append(missing, item)
		}
	}
	sort.Strings(missing)
	return Grounding{OK: len(missing) == 0, Missing: missing}
}

// extractItems returns each item of the summary once, with the spelling of its first occurrence.
func extractItems(summary string) []string {
	cands := candidates(summary)
	sort.Slice(cands, func(i, j int) bool { return cands[i].start < cands[j].start })
	var items []string
	seen := make(map[string]struct{}, len(cands))
	for _, c := range cands {
		item := strings.TrimRight(strings.TrimSpace(c.raw), trailingPunct)
		if utf8.RuneCountInString(item) < minItemLen {
			continue
		}
		if _, prose := proseTokens[strings.ToLower(item)]; prose && c.rule != 0 {
			continue
		}
		key := stripSpace(strings.ToLower(item))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		items = append(items, item)
	}
	return items
}

// candidates collects the matches of rule a and rules b to g.
// On an overlap the longer match wins, then the earlier rule. So CT-DSM-05 beats DSM.
func candidates(summary string) []candidate {
	var all []candidate
	for _, loc := range backtickItem.FindAllStringSubmatchIndex(summary, -1) {
		all = append(all, candidate{loc[0], loc[1], 0, summary[loc[2]:loc[3]]})
	}
	for i, rule := range itemRules {
		for _, loc := range rule.FindAllStringIndex(summary, -1) {
			all = append(all, candidate{loc[0], loc[1], i + 1, summary[loc[0]:loc[1]]})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if li, lj := all[i].end-all[i].start, all[j].end-all[j].start; li != lj {
			return li > lj
		}
		return all[i].rule < all[j].rule
	})
	var kept []candidate
	for _, c := range all {
		if !overlapsAny(kept, c) {
			kept = append(kept, c)
		}
	}
	return kept
}

func overlapsAny(kept []candidate, c candidate) bool {
	for _, k := range kept {
		if c.start < k.end && k.start < c.end {
			return true
		}
	}
	return false
}

// foundIn applies the match rule: plain lower-case substring, or the same with no white space.
func foundIn(item, lowerSource, compactSource string) bool {
	lower := strings.ToLower(item)
	if strings.Contains(lowerSource, lower) {
		return true
	}
	return strings.Contains(compactSource, stripSpace(lower))
}

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
