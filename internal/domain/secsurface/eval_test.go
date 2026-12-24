package secsurface

import (
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// smallOntology is a synthetic TBox and rule set: one class, two types, one fact and a negated derived atom.
func smallOntology(t *testing.T) RuleSet {
	t.Helper()
	tb := icg.TBox{
		Version:   1,
		Classes:   map[string]icg.TBoxClass{"resource": {Abstract: true}, "datastore": {Parent: "resource", Abstract: true}},
		Types:     map[string]string{"db_a": "datastore", "db_b": "datastore"},
		Providers: map[string][]string{"gcp": {"db_a", "db_b"}},
	}
	facts := map[string]Fact{"exposure": {Values: []string{"internal", "internet"}, Source: "test"}}
	refs := References{Version: 1, Families: map[string]RefFamily{"cwe": {IDs: map[string]string{"CWE-284": "x"}}}}
	checks := map[string]Check{"c-open": {ID: "c-open", Refs: []string{"cwe/CWE-284"}}, "c-all": {ID: "c-all", Refs: []string{"cwe/CWE-284"}}}
	rules := []Rule{
		{ID: "r1", Head: &Head{PredDerived, "internal"}, Body: []Literal{{Pred: PredFact, Name: "exposure", Value: "internal"}}},
		{ID: "r2", Head: &Head{PredCheck, "c-open"}, Body: []Literal{{Pred: PredClass, Name: "datastore"}, {Pred: PredDerived, Name: "internal", Not: true}}},
		{ID: "r3", Head: &Head{PredCheck, "c-all"}, Body: []Literal{{Pred: PredClass, Name: "datastore"}}},
	}
	rs, err := Compile(tb, facts, checks, refs, rules)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return rs
}

func TestRequiredChecksStratifiedNegation(t *testing.T) {
	rs := smallOntology(t)
	got := rs.RequiredChecks("db_a", Answers{"fact:exposure": "internet"})
	if !reflect.DeepEqual(got, []string{"c-all", "c-open"}) {
		t.Errorf("internet: %v", got)
	}
	got = rs.RequiredChecks("db_a", Answers{"fact:exposure": "internal"})
	if !reflect.DeepEqual(got, []string{"c-all"}) {
		t.Errorf("internal: the negated derived atom must block c-open: %v", got)
	}
}

func TestUnknownGivesTheUnionOfCompletions(t *testing.T) {
	rs := smallOntology(t)
	tree, err := rs.CompileTree("gcp", "db_b")
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	leaf, err := tree.Evaluate(Answers{})
	if err != nil || !reflect.DeepEqual(leaf.Checks, []string{"c-all", "c-open"}) || !reflect.DeepEqual(leaf.Unknown, []string{"fact:exposure"}) {
		t.Errorf("no answer must give the union and name the unknown fact: %+v %v", leaf, err)
	}
	if _, err := tree.Evaluate(Answers{"fact:exposure": "public"}); err == nil {
		t.Errorf("a value outside the closed set must be an error")
	}
}

// TestQuestionsFollowOnlyTheChecksOfTheType: a derived rule that no check of the type reaches adds no question,
// so it cannot push a tree over MaxQuestions.
func TestQuestionsFollowOnlyTheChecksOfTheType(t *testing.T) {
	rs := smallOntology(t)
	rs.facts["noise"] = Fact{Values: []string{"a", "b"}, Source: "test"}
	rs.rules = append(rs.rules, Rule{ID: "r9", Head: &Head{PredDerived, "unused"}, Body: []Literal{{Pred: PredFact, Name: "noise", Value: "a"}}})
	qs := rs.questions("db_a")
	if len(qs) != 1 || qs[0].key != "fact:exposure" {
		t.Errorf("only fact:exposure may be asked, got %+v", qs)
	}
}
