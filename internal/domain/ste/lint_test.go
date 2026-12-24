package ste

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type vectorViolation struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

type vector struct {
	Name       string            `json:"name"`
	Text       string            `json:"text"`
	Sentences  []string          `json:"sentences"`
	Words      []int             `json:"words"`
	Kinds      []string          `json:"kinds"`
	Violations []vectorViolation `json:"violations"`
}

// TestVectors runs the vector file that the TypeScript twin (ukar-mcp/src/ste/lint.ts) also passes.
func TestVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var vs []vector
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(vs) < 20 {
		t.Fatalf("expected at least 20 vectors, got %d", len(vs))
	}
	for _, v := range vs {
		t.Run(v.Name, func(t *testing.T) {
			r := Lint(v.Text)
			gotSent, gotWords, gotKinds := []string{}, []int{}, []string{}
			for _, s := range r.Sentences {
				gotSent = append(gotSent, s.Text)
				gotWords = append(gotWords, s.Words)
				gotKinds = append(gotKinds, string(s.Kind))
			}
			gotViol := []vectorViolation{}
			for _, x := range r.Violations {
				gotViol = append(gotViol, vectorViolation{Index: x.Index, Reason: x.Reason})
			}
			if !reflect.DeepEqual(gotSent, nonNil(v.Sentences)) {
				t.Errorf("sentences\n got: %q\nwant: %q", gotSent, v.Sentences)
			}
			if !reflect.DeepEqual(gotWords, nonNilInts(v.Words)) {
				t.Errorf("words got %v want %v", gotWords, v.Words)
			}
			if !reflect.DeepEqual(gotKinds, nonNil(v.Kinds)) {
				t.Errorf("kinds got %v want %v", gotKinds, v.Kinds)
			}
			if !reflect.DeepEqual(gotViol, nonNilViol(v.Violations)) {
				t.Errorf("violations got %v want %v", gotViol, v.Violations)
			}
		})
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

func nonNilViol(s []vectorViolation) []vectorViolation {
	if s == nil {
		return []vectorViolation{}
	}
	return s
}

func TestReportOK(t *testing.T) {
	if !Lint("The tool reads one file.").OK() {
		t.Error("a short English sentence must pass")
	}
	if Lint("Não use esta tool.").OK() {
		t.Error("a Portuguese sentence must fail")
	}
}

func TestLimitOf(t *testing.T) {
	if LimitOf(Procedure) != 20 || LimitOf(Description) != 25 {
		t.Errorf("limits are %d and %d", LimitOf(Procedure), LimitOf(Description))
	}
}
