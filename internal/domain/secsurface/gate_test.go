package secsurface

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var gateNow = time.Date(2026, 12, 11, 23, 0, 0, 0, time.UTC)

func failResult(check string, sev Severity, subjects ...string) CheckResult {
	r := CheckResult{CheckID: check, Severity: sev, Verdict: VerdictFail, Fix: "fix " + check}
	for _, s := range subjects {
		r.Outcomes = append(r.Outcomes, Outcome{Subject: s, Verdict: VerdictFail, Evidence: []string{s + ":1"}})
	}
	return r
}

func gateReport(results ...CheckResult) Report {
	return Report{Key: "WS@c#k", Commit: "c", Results: results}
}

func blockedIDs(d GateDecision) []string {
	var out []string
	for _, x := range d.Blocked {
		out = append(out, x.Check+"@"+x.Subject)
	}
	return out
}

func TestDecideBlocksNewCriticalAndHighFails(t *testing.T) {
	r := gateReport(
		failResult("rtdb-root-not-open", SeverityCritical, "database.rules.json"),
		failResult("restrict-public-ingress", SeverityHigh, "svc-a"),
		failResult("auth-mode-declared", SeverityMedium, "svc-a"),
		CheckResult{CheckID: "client-app-auth", Severity: SeverityHigh, Verdict: VerdictNeedsEvidence},
	)
	d := Decide(r, Baseline{Version: 1}, Waivers{Version: 1}, gateNow)
	if d.Allowed || strings.Join(blockedIDs(d), ",") != "restrict-public-ingress@svc-a,rtdb-root-not-open@database.rules.json" {
		t.Fatalf("blocked %v", blockedIDs(d))
	}
	msg := d.Message()
	for _, want := range []string{"rtdb-root-not-open", "Fix: fix rtdb-root-not-open", "restrict-public-ingress", "commit c has 2 blocking fails"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message must hold %q:\n%s", want, msg)
		}
	}
	if Decide(gateReport(failResult("auth-mode-declared", SeverityMedium, "x")), Baseline{Version: 1}, Waivers{Version: 1}, gateNow).Allowed != true {
		t.Error("a medium fail does not block")
	}
}

func TestDecideBaselineAndWaivers(t *testing.T) {
	r := gateReport(failResult("firestore-no-test-mode", SeverityCritical, "firestore.rules", "other.rules"))
	b := Baseline{Version: 1, Entries: []BaselineEntry{{Check: "firestore-no-test-mode", Path: "firestore.rules"}}}
	d := Decide(r, b, Waivers{Version: 1}, gateNow)
	if d.Allowed || len(d.Baselined) != 1 || strings.Join(blockedIDs(d), ",") != "firestore-no-test-mode@other.rules" {
		t.Fatalf("a baseline entry covers only its own subject: %+v", d)
	}
	waiver := func(exp string) Waivers {
		return Waivers{Version: 1, Waivers: []Waiver{{Check: "firestore-no-test-mode", Path: "other.rules", Reason: "migration", Expires: exp, Approver: "owner"}}}
	}
	if d := Decide(r, b, waiver("2026-12-11"), gateNow); !d.Allowed || len(d.Waived) != 1 {
		t.Errorf("a waiver is valid to the end of its expiry day: %+v", d)
	}
	d = Decide(r, b, waiver("2026-12-10"), gateNow)
	if d.Allowed || !strings.Contains(d.Message(), "the waiver expired on 2026-12-10") {
		t.Errorf("an expired waiver is void: %+v", d)
	}
}

// TestDecideErrorFailIsNeverExcused: a broken detector must not pass through a baseline entry or a waiver.
func TestDecideErrorFailIsNeverExcused(t *testing.T) {
	r := gateReport(CheckResult{CheckID: "rtdb-root-not-open", Severity: SeverityCritical, Verdict: VerdictFail, Error: "firebase.json is not a JSON object",
		Outcomes: []Outcome{{Subject: SubjectCommit, Verdict: VerdictFail}}})
	b := Baseline{Version: 1, Entries: []BaselineEntry{{Check: "rtdb-root-not-open", Path: SubjectCommit}}}
	w := Waivers{Version: 1, Waivers: []Waiver{{Check: "rtdb-root-not-open", Path: SubjectCommit, Reason: "r", Expires: "2099-01-01", Approver: "owner"}}}
	d := Decide(r, b, w, gateNow)
	if d.Allowed || len(d.Baselined)+len(d.Waived) != 0 || !strings.Contains(d.Message(), "detector error: firebase.json is not a JSON object") {
		t.Fatalf("an error fail must block: %+v", d)
	}
}

func TestGateFilesValidate(t *testing.T) {
	if err := (Baseline{Version: 1, Entries: []BaselineEntry{{Check: "c", Path: "p"}}}).Validate(); err != nil {
		t.Errorf("valid baseline: %v", err)
	}
	badBaselines := []Baseline{
		{Version: 2},
		{Version: 1, Entries: []BaselineEntry{{Check: "c"}}},
		{Version: 1, Entries: []BaselineEntry{{Check: "c", Path: "p"}, {Check: "c", Path: "p"}}},
	}
	for _, b := range badBaselines {
		if err := b.Validate(); !errors.Is(err, ErrGateFile) {
			t.Errorf("%+v must be refused: %v", b, err)
		}
	}
	good := Waiver{Check: "c", Path: "p", Reason: "r", Expires: "2027-01-31", Approver: "owner"}
	if err := (Waivers{Version: 1, Waivers: []Waiver{good}}).Validate(); err != nil {
		t.Errorf("valid waiver: %v", err)
	}
	noApprover, badDate := good, good
	noApprover.Approver = " "
	badDate.Expires = "31/01/2027"
	for _, x := range []Waiver{noApprover, badDate} {
		if err := (Waivers{Version: 1, Waivers: []Waiver{x}}).Validate(); !errors.Is(err, ErrGateFile) {
			t.Errorf("%+v must be refused: %v", x, err)
		}
	}
}
