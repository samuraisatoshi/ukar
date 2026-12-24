package secsurface

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

type fakeDetector struct{ r DetectorResult }

func (f fakeDetector) Detect(context.Context, Target, Check) DetectorResult { return f.r }

func engineRuleSet(t *testing.T) RuleSet {
	t.Helper()
	tb := icg.TBox{Version: 1, Hash: "tbox1",
		Classes: map[string]icg.TBoxClass{"resource": {Abstract: true}, "datastore": {Parent: "resource", Abstract: true}},
		Types:   map[string]string{"db_a": "datastore"}, Providers: map[string][]string{"gcp": {"db_a"}}}
	rs, err := Compile(tb, map[string]Fact{}, map[string]Check{"c1": {ID: "c1"}}, References{}, []Rule{
		{ID: "r", Head: &Head{PredCheck, "c1"}, Body: []Literal{{Pred: PredClass, Name: "datastore"}}}})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return rs.WithHash("rules1")
}

func onePack(kind DetectorKind, sev Severity) []Pack {
	return []Pack{{ID: "p", Layer: LayerStack, Checks: map[string]Check{"c1": {Class: "datastore", Severity: sev, Rationale: "r", Fix: "f", Detector: Detector{Kind: kind}}}}}
}

func runOne(t *testing.T, kind DetectorKind, sev Severity, d CheckDetector) CheckResult {
	t.Helper()
	res := Resolution{Commit: "abc", Active: []ActivePack{{ID: "p"}}, InputsHash: "in1"}
	rep, err := Run(context.Background(), Target{Workspace: "WS", Commit: "abc"}, engineRuleSet(t), res, onePack(kind, sev), map[DetectorKind]CheckDetector{kind: d})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("results: %+v", rep.Results)
	}
	return rep.Results[0]
}

func pass(subject string) Outcome { return Outcome{Subject: subject, Verdict: VerdictPass} }

func TestEngineInvariants(t *testing.T) {
	cases := map[string]struct {
		kind    DetectorKind
		d       CheckDetector
		want    Verdict
		wantErr string
	}{
		"pass":                {DetectorFileRule, fakeDetector{DetectorResult{Outcomes: []Outcome{pass(SubjectCommit)}}}, VerdictPass, ""},
		"error with pass":     {DetectorFileRule, fakeDetector{DetectorResult{Outcomes: []Outcome{pass(SubjectCommit)}, Err: errors.New("regex broke")}}, VerdictFail, "regex broke"},
		"error alone":         {DetectorSnyk, fakeDetector{DetectorResult{Err: errors.New("scan file for another commit")}}, VerdictFail, "another commit"},
		"attestation pass":    {DetectorAttestation, fakeDetector{DetectorResult{Outcomes: []Outcome{pass(SubjectCommit)}}}, VerdictNeedsEvidence, ""},
		"no outcome":          {DetectorICGPolicy, fakeDetector{DetectorResult{}}, VerdictNeedsEvidence, "no subject"},
		"waived is refused":   {DetectorFileRule, fakeDetector{DetectorResult{Outcomes: []Outcome{{Subject: SubjectCommit, Verdict: VerdictWaived}}}}, VerdictFail, ""},
		"worst over subjects": {DetectorICGPolicy, fakeDetector{DetectorResult{Outcomes: []Outcome{pass("e1"), {Subject: "e2", Verdict: VerdictNeedsEvidence}, pass("e3")}}}, VerdictNeedsEvidence, ""},
		"fail beats needs":    {DetectorICGPolicy, fakeDetector{DetectorResult{Outcomes: []Outcome{{Subject: "e1", Verdict: VerdictNeedsEvidence}, {Subject: "e2", Verdict: VerdictFail}}}}, VerdictFail, ""},
		"missing detector":    {DetectorOntologyRule, nil, VerdictFail, "no detector for kind ontology_rule"},
	}
	for name, tc := range cases {
		r := runOne(t, tc.kind, SeverityHigh, tc.d)
		if r.Verdict != tc.want || !strings.Contains(r.Error, tc.wantErr) {
			t.Errorf("%s: verdict %s error %q, want %s %q", name, r.Verdict, r.Error, tc.want, tc.wantErr)
		}
	}
}

// TestReportIsDeterministic: two runs give equal bytes; outcome order from the detector does not matter.
func TestReportIsDeterministic(t *testing.T) {
	run := func(os []Outcome) []byte {
		res := Resolution{Commit: "abc", Active: []ActivePack{{ID: "p"}}, InputsHash: "in1"}
		d := fakeDetector{DetectorResult{Outcomes: os, Digest: "d1"}}
		rep, err := Run(context.Background(), Target{Workspace: "WS", Commit: "abc"}, engineRuleSet(t), res, onePack(DetectorICGPolicy, SeverityCritical), map[DetectorKind]CheckDetector{DetectorICGPolicy: d})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		b, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	a := run([]Outcome{{Subject: "e2", Verdict: VerdictFail, Evidence: []string{"y", "x"}}, pass("e1")})
	b := run([]Outcome{pass("e1"), {Subject: "e2", Verdict: VerdictFail, Evidence: []string{"x", "y"}}})
	if string(a) != string(b) {
		t.Errorf("reports differ:\n%s\n%s", a, b)
	}
	var rep Report
	if err := json.Unmarshal(a, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Summary.CriticalFail != 1 || rep.Summary.Clean || !strings.HasSuffix(rep.Key, "#in1#"+rep.EvidenceHash) {
		t.Errorf("summary or key: %+v %s", rep.Summary, rep.Key)
	}
}

// TestEvidenceChangesTheKey: the same commit with other evidence gives another key.
func TestEvidenceChangesTheKey(t *testing.T) {
	key := func(digest string) string {
		res := Resolution{Commit: "abc", Active: []ActivePack{{ID: "p"}}, InputsHash: "in1"}
		rep, err := Run(context.Background(), Target{Workspace: "WS", Commit: "abc"}, engineRuleSet(t), res, onePack(DetectorSnyk, SeverityHigh),
			map[DetectorKind]CheckDetector{DetectorSnyk: fakeDetector{DetectorResult{Outcomes: []Outcome{pass(SubjectCommit)}, Digest: digest}}})
		if err != nil {
			t.Fatal(err)
		}
		return rep.Key
	}
	if key("scan-a") == key("scan-b") {
		t.Errorf("the evidence digest must change the key")
	}
}

func TestRunRefusesAMismatchedCommit(t *testing.T) {
	_, err := Run(context.Background(), Target{Workspace: "WS", Commit: "abc"}, engineRuleSet(t), Resolution{Commit: "def"}, nil, nil)
	if err == nil {
		t.Errorf("a target commit that differs from the resolution must be refused")
	}
}

func TestInactivePackIsNotRun(t *testing.T) {
	res := Resolution{Commit: "abc", Active: []ActivePack{}, InputsHash: "in1"}
	rep, err := Run(context.Background(), Target{Workspace: "WS", Commit: "abc"}, engineRuleSet(t), res, onePack(DetectorFileRule, SeverityHigh), nil)
	if err != nil || len(rep.Results) != 0 || rep.Summary.Clean {
		t.Errorf("no active pack gives no result and is never clean: %+v %v", rep, err)
	}
}
