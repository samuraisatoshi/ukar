package secsurface

// tree.go — the decision tree compiler: one tree for each platform and technology (CD-SECSURF-ONTOLOGY).
// Definitions of totality, no silent pass, inheritance and monotonic gate: obsidian-vault/12-Scope-Docs/CD-SECSURF-ONTOLOGY.md.

import (
	"fmt"
	"reflect"
	"sort"
)

// MaxQuestions bounds the questions of one tree. A tree with more is an error, never a cut tree.
const MaxQuestions = 8

// Tree status values of TreeFor.
const (
	StatusTree   = "tree"
	StatusNoTree = "no_tree"
)

// Leaf lists the required checks and the questions that were unknown on its path.
type Leaf struct {
	Checks  []string `json:"checks"`
	Unknown []string `json:"unknown,omitempty"`
}

// Branch is one answer of a question and its subtree. The last branch of a question is always Unknown.
type Branch struct {
	Value string `json:"value"`
	Node  *Node  `json:"node"`
}

// Node is a question with its branches, or a leaf.
type Node struct {
	Question string   `json:"question,omitempty"`
	Branches []Branch `json:"branches,omitempty"`
	Leaf     *Leaf    `json:"leaf,omitempty"`
}

// Tree is the decision tree of one technology (an ICG type) on one platform (its TBox provider).
type Tree struct {
	Platform string `json:"platform"`
	Type     string `json:"type"`
	Root     *Node  `json:"root"`
}

// TreeResult is the answer of TreeFor. A pair with no tree is StatusNoTree, never an empty check list.
type TreeResult struct {
	Status string `json:"status"`
	Tree   *Tree  `json:"tree,omitempty"`
}

type question struct {
	key    string
	values []string
}

// questions gives, in sorted order, the fact and rel questions that a check of typeID can depend on:
// the literals of each check rule whose class literals hold, and of the derived rules they reach.
func (rs RuleSet) questions(typeID string) []question {
	keys := map[string][]string{}
	seen := map[string]bool{}
	var visit func(r Rule)
	visit = func(r Rule) {
		for _, l := range r.Body {
			switch l.Pred {
			case PredFact:
				keys[QuestionKey(PredFact, l.Name)] = rs.facts[l.Name].Values
			case PredRel:
				keys[QuestionKey(PredRel, l.Name)] = RelValues
			case PredDerived:
				if seen[l.Name] {
					continue
				}
				seen[l.Name] = true
				for _, d := range rs.rules {
					if d.Head.Pred == PredDerived && d.Head.Name == l.Name && rs.classApplies(d, typeID) {
						visit(d)
					}
				}
			}
		}
	}
	for _, r := range rs.rules {
		if r.Head.Pred == PredCheck && rs.classApplies(r, typeID) {
			visit(r)
		}
	}
	out := make([]question, 0, len(keys))
	for k, v := range keys {
		out = append(out, question{key: k, values: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

// CompileTree builds the tree of typeID on platform. Each path of answers ends in a leaf.
func (rs RuleSet) CompileTree(platform, typeID string) (Tree, error) {
	if _, ok := rs.tbox.ClassOf(typeID); !ok {
		return Tree{}, fmt.Errorf("%w: type %q is not in the TBox", ErrOntologyInvalid, typeID)
	}
	qs := rs.questions(typeID)
	if len(qs) > MaxQuestions {
		return Tree{}, fmt.Errorf("%w: type %q has %d questions, the maximum is %d", ErrOntologyInvalid, typeID, len(qs), MaxQuestions)
	}
	return Tree{Platform: platform, Type: typeID, Root: rs.build(typeID, qs, 0, Answers{})}, nil
}

func (rs RuleSet) build(typeID string, qs []question, i int, a Answers) *Node {
	if i == len(qs) {
		return &Node{Leaf: rs.leafFor(typeID, qs, a)}
	}
	q := qs[i]
	n := &Node{Question: q.key}
	for _, v := range append(append([]string{}, q.values...), Unknown) {
		a[q.key] = v
		n.Branches = append(n.Branches, Branch{Value: v, Node: rs.build(typeID, qs, i+1, a)})
	}
	delete(a, q.key)
	return collapse(n)
}

// collapse replaces a question by a leaf when no answer, unknown included, changes the result.
func collapse(n *Node) *Node {
	var first *Leaf
	for _, b := range n.Branches {
		if b.Node.Leaf == nil {
			return n
		}
		l := Leaf{Checks: b.Node.Leaf.Checks, Unknown: without(b.Node.Leaf.Unknown, n.Question)}
		if first == nil {
			first = &l
		} else if !reflect.DeepEqual(*first, l) {
			return n
		}
	}
	return &Node{Leaf: first}
}

// leafFor gives the union of the checks over each completion of the unknown answers of a.
func (rs RuleSet) leafFor(typeID string, qs []question, a Answers) *Leaf {
	var unknown []question
	for _, q := range qs {
		if a[q.key] == Unknown {
			unknown = append(unknown, q)
		}
	}
	set := map[string]bool{}
	complete := Answers{}
	for k, v := range a {
		complete[k] = v
	}
	var walk func(j int)
	walk = func(j int) {
		if j == len(unknown) {
			for _, c := range rs.RequiredChecks(typeID, complete) {
				set[c] = true
			}
			return
		}
		for _, v := range unknown[j].values {
			complete[unknown[j].key] = v
			walk(j + 1)
		}
	}
	walk(0)
	leaf := &Leaf{Checks: sortedSet(set)}
	for _, q := range unknown {
		leaf.Unknown = append(leaf.Unknown, q.key)
	}
	return leaf
}

// CompileTrees builds a tree for each type of each TBox provider, sorted by platform and type.
func (rs RuleSet) CompileTrees() ([]Tree, error) {
	var out []Tree
	for _, p := range sortedKeys(rs.tbox.Providers) {
		types := append([]string{}, rs.tbox.Providers[p]...)
		sort.Strings(types)
		for _, typeID := range types {
			t, err := rs.CompileTree(p, typeID)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// TreeFor finds the tree of a platform and type. A missing pair gives StatusNoTree.
func TreeFor(trees []Tree, platform, typeID string) TreeResult {
	for i := range trees {
		if trees[i].Platform == platform && trees[i].Type == typeID {
			return TreeResult{Status: StatusTree, Tree: &trees[i]}
		}
	}
	return TreeResult{Status: StatusNoTree}
}

// Evaluate walks the tree. A missing answer is Unknown. A value outside the closed set is an error.
func (t Tree) Evaluate(a Answers) (Leaf, error) {
	n := t.Root
	for n.Leaf == nil {
		v, ok := a[n.Question]
		if !ok {
			v = Unknown
		}
		var next *Node
		for _, b := range n.Branches {
			if b.Value == v {
				next = b.Node
			}
		}
		if next == nil {
			return Leaf{}, fmt.Errorf("%w: tree %s/%s: %s has no value %q", ErrOntologyInvalid, t.Platform, t.Type, n.Question, v)
		}
		n = next
	}
	return *n.Leaf, nil
}

func without(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
