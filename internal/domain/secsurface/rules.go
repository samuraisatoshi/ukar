// Package secsurface is the security surface model (EP-SECURITY-SURFACE-GATE).
// rules.go — Horn rules with stratified negation over TBox classes (CD-SECSURF-ONTOLOGY).
// Rules: obsidian-vault/12-Scope-Docs/CD-SECSURF-ONTOLOGY.md.
package secsurface

import (
	"errors"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ErrOntologyInvalid wraps each reason why the security ontology does not compile.
var ErrOntologyInvalid = errors.New("secsurface: ontology invalid")

// Literal predicates. A class literal is settled from the TBox. The others are questions or rule heads.
const (
	PredClass   = "class"
	PredFact    = "fact"
	PredRel     = "rel"
	PredDerived = "derived"
	PredCheck   = "check"
)

// RelValues are the values of a rel question: the subject has an edge of that relation class, or not.
var RelValues = []string{"yes", "no"}

// Literal is one body atom. It is a map in YAML, so a later card can add optional keys.
type Literal struct {
	Pred  string `yaml:"pred" json:"pred"`
	Name  string `yaml:"name" json:"name"`
	Value string `yaml:"value,omitempty" json:"value,omitempty"`
	Not   bool   `yaml:"not,omitempty" json:"not,omitempty"`
}

// Head is the conclusion of a rule: a check is required, or a derived predicate holds.
type Head struct {
	Pred string `yaml:"pred" json:"pred"`
	Name string `yaml:"name" json:"name"`
}

// Rule is one Horn clause. Two rules with the same head are a disjunction.
type Rule struct {
	ID   string    `yaml:"id" json:"id"`
	Head *Head     `yaml:"head" json:"head"`
	Body []Literal `yaml:"body" json:"body"`
}

// Fact is one question that a resolver answers. Values is a closed set. Source names where the answer comes from.
type Fact struct {
	Values []string `yaml:"values" json:"values"`
	Source string   `yaml:"source" json:"source"`
}

// RuleSet is a compiled, valid rule set. Build it only with Compile.
type RuleSet struct {
	tbox    icg.TBox
	rules   []Rule
	checks  map[string]Check
	facts   map[string]Fact
	stratum map[string]int // derived predicate -> stratum
	maxStr  int
	hash    string
}

// Compile validates the rules against the TBox, the fact vocabulary, the checks and the references.
// The TBox must be valid (icgapp.ParseTBox refuses an is_a cycle).
func Compile(tbox icg.TBox, facts map[string]Fact, checks map[string]Check, refs References, rules []Rule) (RuleSet, error) {
	if err := tbox.Validate(); err != nil {
		return RuleSet{}, fmt.Errorf("%w: tbox: %w", ErrOntologyInvalid, err)
	}
	if err := validateFacts(facts); err != nil {
		return RuleSet{}, err
	}
	if err := validateChecks(checks, refs); err != nil {
		return RuleSet{}, err
	}
	heads := map[string]bool{}
	used := map[string]bool{}
	ids := map[string]bool{}
	for _, r := range rules {
		if r.ID == "" || ids[r.ID] {
			return RuleSet{}, fmt.Errorf("%w: rule id %q is empty or not unique", ErrOntologyInvalid, r.ID)
		}
		ids[r.ID] = true
		if err := validateRule(r, tbox, facts, checks); err != nil {
			return RuleSet{}, err
		}
		if r.Head.Pred == PredDerived {
			heads[r.Head.Name] = true
		} else {
			used[r.Head.Name] = true
		}
	}
	for _, r := range rules {
		for _, l := range r.Body {
			if l.Pred == PredDerived && !heads[l.Name] {
				return RuleSet{}, fmt.Errorf("%w: rule %s: derived %q is the head of no rule", ErrOntologyInvalid, r.ID, l.Name)
			}
		}
	}
	for id := range checks {
		if !used[id] {
			return RuleSet{}, fmt.Errorf("%w: check %q is the head of no rule", ErrOntologyInvalid, id)
		}
	}
	str, maxStr, err := stratify(rules, len(heads))
	if err != nil {
		return RuleSet{}, err
	}
	return RuleSet{tbox: tbox, rules: rules, checks: checks, facts: facts, stratum: str, maxStr: maxStr}, nil
}

func validateFacts(facts map[string]Fact) error {
	for name, f := range facts {
		if len(f.Values) < 2 || f.Source == "" {
			return fmt.Errorf("%w: fact %q needs 2 or more values and a source", ErrOntologyInvalid, name)
		}
		seen := map[string]bool{}
		for _, v := range f.Values {
			if v == "" || v == Unknown || seen[v] {
				return fmt.Errorf("%w: fact %q: value %q is empty, reserved or not unique", ErrOntologyInvalid, name, v)
			}
			seen[v] = true
		}
	}
	return nil
}

func validateChecks(checks map[string]Check, refs References) error {
	used := map[string]bool{}
	for id, c := range checks {
		if id == "" {
			return fmt.Errorf("%w: a check has no id", ErrOntologyInvalid)
		}
		for _, ref := range c.Refs {
			if !refs.Has(ref) {
				return fmt.Errorf("%w: check %q: ref %q is not in the pinned reference file", ErrOntologyInvalid, id, ref)
			}
			used[ref] = true
		}
	}
	for _, ref := range refs.All() {
		if !used[ref] {
			return fmt.Errorf("%w: ref %q is in the reference file but no check uses it", ErrOntologyInvalid, ref)
		}
	}
	return nil
}

func validateRule(r Rule, tbox icg.TBox, facts map[string]Fact, checks map[string]Check) error {
	if r.Head == nil || r.Head.Name == "" {
		return fmt.Errorf("%w: rule %s has no head", ErrOntologyInvalid, r.ID)
	}
	switch r.Head.Pred {
	case PredDerived:
	case PredCheck:
		if _, ok := checks[r.Head.Name]; !ok {
			return fmt.Errorf("%w: rule %s: unknown check %q", ErrOntologyInvalid, r.ID, r.Head.Name)
		}
	default:
		return fmt.Errorf("%w: rule %s: head pred %q must be check or derived", ErrOntologyInvalid, r.ID, r.Head.Pred)
	}
	if len(r.Body) == 0 {
		return fmt.Errorf("%w: rule %s has an empty body", ErrOntologyInvalid, r.ID)
	}
	for _, l := range r.Body {
		if err := validateLiteral(l, tbox, facts); err != nil {
			return fmt.Errorf("%w: rule %s: %v", ErrOntologyInvalid, r.ID, err)
		}
	}
	return nil
}

func validateLiteral(l Literal, tbox icg.TBox, facts map[string]Fact) error {
	switch l.Pred {
	case PredClass:
		if !tbox.KnownClass(l.Name) {
			return fmt.Errorf("unknown class %q", l.Name)
		}
	case PredRel:
		if _, ok := tbox.Relations[l.Name]; !ok {
			return fmt.Errorf("unknown relation class %q", l.Name)
		}
	case PredFact:
		f, ok := facts[l.Name]
		if !ok {
			return fmt.Errorf("unknown fact %q", l.Name)
		}
		if !contains(f.Values, l.Value) {
			return fmt.Errorf("fact %q has no value %q", l.Name, l.Value)
		}
		return nil
	case PredDerived:
	default:
		return fmt.Errorf("literal pred %q must be class, fact, rel or derived", l.Pred)
	}
	if l.Value != "" {
		return fmt.Errorf("literal %s %q takes no value", l.Pred, l.Name)
	}
	return nil
}

// stratify gives each derived predicate a stratum: a positive body atom has a stratum not above the head,
// a negated one a stratum below it. A stratum above the number of heads means negation in a cycle.
func stratify(rules []Rule, nHeads int) (map[string]int, int, error) {
	str := map[string]int{}
	for changed := true; changed; {
		changed = false
		for _, r := range rules {
			if r.Head.Pred != PredDerived {
				continue
			}
			for _, l := range r.Body {
				if l.Pred != PredDerived {
					continue
				}
				need := str[l.Name]
				if l.Not {
					need++
				}
				if str[r.Head.Name] < need {
					str[r.Head.Name] = need
					changed = true
					if need > nHeads {
						return nil, 0, fmt.Errorf("%w: negation of %q is in a cycle (rule %s); the rules are not stratified", ErrOntologyInvalid, l.Name, r.ID)
					}
				}
			}
		}
	}
	maxStr := 0
	for _, s := range str {
		if s > maxStr {
			maxStr = s
		}
	}
	return str, maxStr, nil
}

// Checks gives the check ids in sorted order.
func (rs RuleSet) Checks() []string {
	out := make([]string, 0, len(rs.checks))
	for id := range rs.checks {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// TBoxHash is the hash of the TBox that the rules were compiled against.
func (rs RuleSet) TBoxHash() string { return rs.tbox.Hash }

// WithHash gives a copy with the hash of the source files. The app layer sets it.
func (rs RuleSet) WithHash(h string) RuleSet { rs.hash = h; return rs }

// Hash is the hash of the source files (rules, facts and references).
func (rs RuleSet) Hash() string { return rs.hash }

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
