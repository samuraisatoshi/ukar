package agentrules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ValueRule finds the values that the layers state for one setting. It is immutable.
// It may carry the decided value: a layer that states another value is then a conflict.
type ValueRule struct {
	name     string
	expected string
	patterns []*regexp.Regexp
}

// NewValueRule compiles the patterns. Each pattern needs exactly one capture group: the value.
func NewValueRule(name string, patterns ...string) (ValueRule, error) {
	if name == "" || len(patterns) == 0 {
		return ValueRule{}, fmt.Errorf("%w: a value rule needs a name and one pattern", ErrInvalid)
	}
	res := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return ValueRule{}, fmt.Errorf("%w: rule %q pattern %q: %v", ErrInvalid, name, p, err)
		}
		if re.NumSubexp() != 1 {
			return ValueRule{}, fmt.Errorf("%w: rule %q pattern %q has %d capture groups, want 1", ErrInvalid, name, p, re.NumSubexp())
		}
		res = append(res, re)
	}
	return ValueRule{name: name, patterns: res}, nil
}

// WithExpected returns a copy of the rule that carries the decided value.
func (r ValueRule) WithExpected(value string) ValueRule {
	r.expected = strings.TrimSpace(value)
	return r
}

// Name is the setting that the rule watches.
func (r ValueRule) Name() string { return r.name }

// Expected is the decided value, or an empty text when none is decided.
func (r ValueRule) Expected() string { return r.expected }

// Values returns the distinct values that the text states, in order of appearance.
func (r ValueRule) Values(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, re := range r.patterns {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if v := strings.TrimSpace(m[1]); !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// ConflictValue is one value and the layers that state it.
type ConflictValue struct {
	Value  string
	Layers []string
}

// Conflict is a setting that the layers state with different values, or with a value that is not the decided one.
type Conflict struct {
	Rule     string
	Expected string
	Values   []ConflictValue
}

// FindConflicts returns one conflict for each rule that fails, sorted by rule.
// A rule with no decided value fails on two different values. A rule with one fails on any other value.
func FindConflicts(layers []Layer, rules []ValueRule) []Conflict {
	var out []Conflict
	for _, r := range rules {
		by := map[string][]string{}
		for _, l := range layers {
			for _, v := range r.Values(l.Text()) {
				by[v] = append(by[v], l.Name())
			}
		}
		if !disagree(by, r.expected) {
			continue
		}
		c := Conflict{Rule: r.Name(), Expected: r.expected}
		for v, names := range by {
			c.Values = append(c.Values, ConflictValue{Value: v, Layers: names})
		}
		sort.Slice(c.Values, func(i, j int) bool { return c.Values[i].Value < c.Values[j].Value })
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rule < out[j].Rule })
	return out
}

func disagree(by map[string][]string, expected string) bool {
	if expected == "" {
		return len(by) >= 2
	}
	for v := range by {
		if v != expected {
			return true
		}
	}
	return false
}

// DefaultValueRules are the three settings that disagreed when the audit was made, with the decided values.
// The decisions are in the scope doc 12-Scope-Docs/CD-AGENT-RULES-SINGLE-SOURCE.md.
func DefaultValueRules() []ValueRule {
	return []ValueRule{
		mustRule("lines-per-file", "540",
			`(?i)(?:≤|<=|at most|no more than|more than|up to|maximum of)\s*(\d{3})\s*(?:loc|lines)`,
			`(?i)loc\s*(?:≤|<=)\s*(\d{3})`,
			`(?i)(\d{3})\s*(?:loc|lines)\s*(?:or fewer|or less|at most|maximum|per file)`),
		mustRule("commit-format", "Add X (CD-XXX)", `(Add X \(CD-XXX\))`, `(<verb>\(CD-XXX\):)`),
		mustRule("trunk-branch", "main", `(?i)dev\s*(?:->|→)\s*staging\s*(?:->|→)\s*(main|master)\b`),
	}
}

func mustRule(name, expected string, patterns ...string) ValueRule {
	r, err := NewValueRule(name, patterns...)
	if err != nil {
		panic(err)
	}
	return r.WithExpected(expected)
}
