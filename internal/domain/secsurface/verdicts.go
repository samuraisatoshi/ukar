package secsurface

// verdicts.go — the verdict of each ontology_rule check for one resource (CD-SECSURF-EVALUATOR).
// fail: the check holds in every completion of the unknown answers; needs_evidence: in some;
// pass: in none. A leaf-level unknown never softens a definite fail.

import "fmt"

// CheckVerdicts gives the verdict of each check whose rule class applies to typeID. A missing answer
// is unknown. An answer outside the closed set of its question is an error.
func (rs RuleSet) CheckVerdicts(typeID string, a Answers) (map[string]Verdict, []string, error) {
	qs := rs.questions(typeID)
	complete := Answers{}
	var unknown []question
	for _, q := range qs {
		v, ok := a[q.key]
		if !ok || v == Unknown {
			unknown = append(unknown, q)
			continue
		}
		if !contains(q.values, v) {
			return nil, nil, fmt.Errorf("%w: type %s: %s has no value %q (allowed %v)", ErrOntologyInvalid, typeID, q.key, v, q.values)
		}
		complete[q.key] = v
	}
	count := map[string]int{}
	total := 0
	var walk func(j int)
	walk = func(j int) {
		if j == len(unknown) {
			total++
			for _, c := range rs.RequiredChecks(typeID, complete) {
				count[c]++
			}
			return
		}
		for _, v := range unknown[j].values {
			complete[unknown[j].key] = v
			walk(j + 1)
		}
		delete(complete, unknown[j].key)
	}
	walk(0)
	out := map[string]Verdict{}
	for _, r := range rs.rules {
		if r.Head.Pred != PredCheck || !rs.classApplies(r, typeID) {
			continue
		}
		switch n := count[r.Head.Name]; {
		case n == total:
			out[r.Head.Name] = VerdictFail
		case n > 0:
			out[r.Head.Name] = VerdictNeedsEvidence
		default:
			out[r.Head.Name] = VerdictPass
		}
	}
	keys := make([]string, 0, len(unknown))
	for _, q := range unknown {
		keys = append(keys, q.key)
	}
	return out, keys, nil
}
