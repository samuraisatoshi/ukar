package secsurfaceapp

import (
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

func failOn(id string, sev secsurface.Severity, subjects ...string) secsurface.CheckResult {
	r := secsurface.CheckResult{CheckID: id, Severity: sev, Verdict: secsurface.VerdictFail, Fix: "f"}
	for _, s := range subjects {
		r.Outcomes = append(r.Outcomes, secsurface.Outcome{Subject: s, Verdict: secsurface.VerdictFail, Evidence: []string{s}})
	}
	return r
}

func TestBaselineFromReportIsTheInverseOfDecide(t *testing.T) {
	passing := failOn("c-pass", secsurface.SeverityCritical)
	passing.Verdict, passing.Outcomes = secsurface.VerdictPass, []secsurface.Outcome{{Subject: "a", Verdict: secsurface.VerdictPass}}
	mixed := failOn("c-mixed", secsurface.SeverityHigh, "z.rules", "a.rules", "a.rules")
	mixed.Outcomes = append(mixed.Outcomes, secsurface.Outcome{Subject: "ok.rules", Verdict: secsurface.VerdictPass})
	rep := secsurface.Report{Commit: "c", Results: []secsurface.CheckResult{
		failOn("c-crit", secsurface.SeverityCritical, "firestore.rules"), mixed, passing,
		failOn("c-medium", secsurface.SeverityMedium, "m.rules"),
	}}
	b, err := BaselineFromReport(rep)
	if err != nil {
		t.Fatal(err)
	}
	want := []secsurface.BaselineEntry{{Check: "c-crit", Path: "firestore.rules"}, {Check: "c-mixed", Path: "a.rules"}, {Check: "c-mixed", Path: "z.rules"}}
	if len(b.Entries) != len(want) {
		t.Fatalf("entries: %+v", b.Entries)
	}
	for i := range want {
		if b.Entries[i] != want[i] {
			t.Errorf("entry %d: %+v, want %+v (sorted, no medium, no pass, no duplicate)", i, b.Entries[i], want[i])
		}
	}
	d := secsurface.Decide(rep, b, secsurface.Waivers{Version: 1}, time.Now())
	if !d.Allowed || len(d.Baselined) != 4 {
		t.Errorf("Decide must allow the report of its own baseline: %+v", d)
	}
	if empty, err := BaselineFromReport(secsurface.Report{Commit: "c"}); err != nil || empty.Entries == nil || len(empty.Entries) != 0 {
		t.Errorf("a clean report gives an empty list, not null: %+v %v", empty, err)
	}
}

func TestBaselineFromReportRefusesADetectorError(t *testing.T) {
	broken := failOn("c-broken", secsurface.SeverityCritical)
	broken.Error = "read firebase.json: bad json"
	if _, err := BaselineFromReport(secsurface.Report{Commit: "c", Results: []secsurface.CheckResult{broken}}); err == nil || !strings.Contains(err.Error(), "c-broken: read firebase.json") {
		t.Errorf("a detector error must fail the baseline: %v", err)
	}
	broken.Severity = secsurface.SeverityLow
	if _, err := BaselineFromReport(secsurface.Report{Commit: "c", Results: []secsurface.CheckResult{broken}}); err != nil {
		t.Errorf("a low check error does not block the gate, so it does not block the baseline: %v", err)
	}
}
