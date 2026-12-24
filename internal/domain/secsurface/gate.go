package secsurface

// gate.go — the pure decision of the PR gate (CD-SECSURF-FIREBASE-PR-GATE).
// Spec: obsidian-vault/12-Scope-Docs/CD-SECSURF-FIREBASE-PR-GATE.md.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrGateFile marks a baseline or waiver file that is not valid.
var ErrGateFile = errors.New("secsurface: gate file invalid")

// GateFileVersion is the only version of the baseline and waiver files.
const GateFileVersion = 1

// WaiverDateLayout is the layout of a waiver expiry date. A waiver is valid to the end of that day, UTC.
const WaiverDateLayout = "2006-01-02"

// BaselineEntry is a known fail. Path is the outcome subject: a file path, an entity id or "commit".
type BaselineEntry struct {
	Check string `yaml:"check" json:"check"`
	Path  string `yaml:"path" json:"path"`
}

// Baseline is the file .ukar/security-surface/baseline.yaml of the target branch.
type Baseline struct {
	Version int             `yaml:"version" json:"version"`
	Entries []BaselineEntry `yaml:"entries" json:"entries"`
}

// Waiver allows one fail until its expiry. It is an owner decision.
type Waiver struct {
	Check    string `yaml:"check" json:"check"`
	Path     string `yaml:"path" json:"path"`
	Reason   string `yaml:"reason" json:"reason"`
	Expires  string `yaml:"expires" json:"expires"`
	Approver string `yaml:"approver" json:"approver"`
}

// Waivers is the file .ukar/security-surface/waivers.yaml of the target branch.
type Waivers struct {
	Version int      `yaml:"version" json:"version"`
	Waivers []Waiver `yaml:"waivers" json:"waivers"`
}

// Validate checks the baseline: version 1, check and path set, no duplicate entry.
func (b Baseline) Validate() error {
	if b.Version != GateFileVersion {
		return fmt.Errorf("%w: baseline version %d, want %d", ErrGateFile, b.Version, GateFileVersion)
	}
	seen := map[BaselineEntry]bool{}
	for i, e := range b.Entries {
		if strings.TrimSpace(e.Check) == "" || strings.TrimSpace(e.Path) == "" {
			return fmt.Errorf("%w: baseline entry %d needs check and path", ErrGateFile, i)
		}
		if seen[e] {
			return fmt.Errorf("%w: baseline entry %s %s is a duplicate", ErrGateFile, e.Check, e.Path)
		}
		seen[e] = true
	}
	return nil
}

// Validate checks the waivers: version 1, every field set, a valid expiry date.
func (w Waivers) Validate() error {
	if w.Version != GateFileVersion {
		return fmt.Errorf("%w: waivers version %d, want %d", ErrGateFile, w.Version, GateFileVersion)
	}
	for i, x := range w.Waivers {
		for name, v := range map[string]string{"check": x.Check, "path": x.Path, "reason": x.Reason, "expires": x.Expires, "approver": x.Approver} {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("%w: waiver %d needs %s", ErrGateFile, i, name)
			}
		}
		if _, err := time.Parse(WaiverDateLayout, x.Expires); err != nil {
			return fmt.Errorf("%w: waiver %d expires %q is not a date YYYY-MM-DD", ErrGateFile, i, x.Expires)
		}
	}
	return nil
}

// validAt is true while now is on or before the expiry day.
func (x Waiver) validAt(now time.Time) bool {
	day, err := time.Parse(WaiverDateLayout, x.Expires)
	return err == nil && now.UTC().Before(day.AddDate(0, 0, 1))
}

// GateItem is one fail that the gate judged.
type GateItem struct {
	Check    string   `json:"check"`
	Severity Severity `json:"severity"`
	Subject  string   `json:"subject"`
	Fix      string   `json:"fix,omitempty"`
	Reason   string   `json:"reason"`
}

// GateDecision is the result of the gate on one report.
type GateDecision struct {
	Allowed   bool       `json:"allowed"`
	Commit    string     `json:"commit"`
	ReportKey string     `json:"report_key"`
	Blocked   []GateItem `json:"blocked"`
	Baselined []GateItem `json:"baselined,omitempty"`
	Waived    []GateItem `json:"waived,omitempty"`
}

// blocks is true for the severities that the gate refuses.
func blocks(s Severity) bool { return s == SeverityCritical || s == SeverityHigh }

// BlocksGate is true for a severity whose fail the PR gate refuses (critical and high).
func BlocksGate(s Severity) bool { return blocks(s) }

// Decide refuses each critical or high fail that is not in the baseline and has no valid waiver.
// A fail from a detector error never matches a baseline entry or a waiver.
func Decide(r Report, b Baseline, w Waivers, now time.Time) GateDecision {
	d := GateDecision{Commit: r.Commit, ReportKey: r.Key}
	known := make(map[BaselineEntry]bool, len(b.Entries))
	for _, e := range b.Entries {
		known[e] = true
	}
	for _, res := range r.Results {
		if res.Verdict != VerdictFail || !blocks(res.Severity) {
			continue
		}
		if res.Error != "" {
			d.Blocked = append(d.Blocked, GateItem{Check: res.CheckID, Severity: res.Severity, Subject: SubjectCommit, Fix: res.Fix,
				Reason: "detector error: " + res.Error})
			continue
		}
		for _, o := range res.Outcomes {
			if o.Verdict != VerdictFail {
				continue
			}
			item := GateItem{Check: res.CheckID, Severity: res.Severity, Subject: o.Subject, Fix: res.Fix}
			switch {
			case known[BaselineEntry{Check: res.CheckID, Path: o.Subject}]:
				item.Reason = "in the baseline"
				d.Baselined = append(d.Baselined, item)
			case waived(w, res.CheckID, o.Subject, now, &item):
				d.Waived = append(d.Waived, item)
			default:
				if item.Reason == "" {
					item.Reason = "new fail: " + strings.Join(o.Evidence, "; ")
				}
				d.Blocked = append(d.Blocked, item)
			}
		}
	}
	for _, xs := range [][]GateItem{d.Blocked, d.Baselined, d.Waived} {
		sort.Slice(xs, func(i, j int) bool { return xs[i].Check+"\x00"+xs[i].Subject < xs[j].Check+"\x00"+xs[j].Subject })
	}
	d.Allowed = len(d.Blocked) == 0
	return d
}

// waived sets item.Reason. An expired waiver is void, and the reason says so.
func waived(w Waivers, check, subject string, now time.Time, item *GateItem) bool {
	for _, x := range w.Waivers {
		if x.Check != check || x.Path != subject {
			continue
		}
		if x.validAt(now) {
			item.Reason = "waived until " + x.Expires + " by " + x.Approver + ": " + x.Reason
			return true
		}
		item.Reason = "the waiver expired on " + x.Expires
	}
	return false
}

// Message gives the refusal text: one line for each blocked fail, with its fix hint.
func (d GateDecision) Message() string {
	var b strings.Builder
	fmt.Fprintf(&b, "security surface gate: commit %s has %d blocking fails", d.Commit, len(d.Blocked))
	for _, x := range d.Blocked {
		fmt.Fprintf(&b, "\n- %s %s at %s: %s. Fix: %s", x.Severity, x.Check, x.Subject, x.Reason, x.Fix)
	}
	return b.String()
}
