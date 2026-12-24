package secsurface

// eval.go — stratified evaluation of the rules for one technology and one complete answer set (CD-SECSURF-ONTOLOGY).

import "sort"

// Unknown is the answer to a question that a resolver could not settle. It is never a declared fact value.
const Unknown = "unknown"

// Answers maps a question key (see QuestionKey) to its value.
type Answers map[string]string

// QuestionKey is the key of a fact or rel question, for example "fact:exposure" or "rel:reads_secret".
func QuestionKey(pred, name string) string { return pred + ":" + name }

// RequiredChecks gives the sorted checks that the rules require for typeID under a complete answer set.
// A missing answer counts as false for each literal that reads it; the tree compiler never calls it so.
func (rs RuleSet) RequiredChecks(typeID string, a Answers) []string {
	derived := map[string]bool{}
	for s := 0; s <= rs.maxStr; s++ {
		for changed := true; changed; {
			changed = false
			for _, r := range rs.rules {
				if r.Head.Pred != PredDerived || rs.stratum[r.Head.Name] != s || derived[r.Head.Name] {
					continue
				}
				if rs.bodyHolds(r, typeID, a, derived) {
					derived[r.Head.Name] = true
					changed = true
				}
			}
		}
	}
	set := map[string]bool{}
	for _, r := range rs.rules {
		if r.Head.Pred == PredCheck && rs.bodyHolds(r, typeID, a, derived) {
			set[r.Head.Name] = true
		}
	}
	return sortedSet(set)
}

func (rs RuleSet) bodyHolds(r Rule, typeID string, a Answers, derived map[string]bool) bool {
	for _, l := range r.Body {
		if rs.literalHolds(l, typeID, a, derived) == l.Not {
			return false
		}
	}
	return true
}

// literalHolds gives the truth of the atom, before its negation.
func (rs RuleSet) literalHolds(l Literal, typeID string, a Answers, derived map[string]bool) bool {
	switch l.Pred {
	case PredClass:
		return rs.tbox.IsA(typeID, l.Name)
	case PredFact:
		return a[QuestionKey(PredFact, l.Name)] == l.Value
	case PredRel:
		return a[QuestionKey(PredRel, l.Name)] == "yes"
	case PredDerived:
		return derived[l.Name]
	}
	return false
}

// classApplies reports whether the class literals of r hold for typeID. Other literals are left open.
func (rs RuleSet) classApplies(r Rule, typeID string) bool {
	for _, l := range r.Body {
		if l.Pred == PredClass && rs.tbox.IsA(typeID, l.Name) == l.Not {
			return false
		}
	}
	return true
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
