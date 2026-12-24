package secsurfaceapp

// detect_store.go — the detectors that read stored state: icg_policy and snyk (CD-SECSURF-EVALUATOR).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// icgPolicyDetector reuses the ICG evaluator through its read-only path. It loads once for a run.
type icgPolicyDetector struct {
	policies PolicyReader
	once     sync.Once
	results  []icgapp.EnvRuleResult
	entities int
	active   map[string]bool
	err      error
}

func (d *icgPolicyDetector) load(ctx context.Context, ws string) {
	if d.policies == nil {
		d.err = fmt.Errorf("icg_policy: no policy reader")
		return
	}
	if d.active, d.err = d.policies.ActivePolicyIDs(ctx); d.err != nil {
		return
	}
	d.results, d.entities, d.err = d.policies.CollectAllEnvs(ctx, ws)
}

func (d *icgPolicyDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	d.once.Do(func() { d.load(ctx, t.Workspace) })
	if d.err != nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("icg_policy %s: %w", c.ID, d.err)}
	}
	if !d.active[c.ICGPolicy] {
		return secsurface.DetectorResult{Err: fmt.Errorf("icg_policy %s: %q is not an active ICG policy", c.ID, c.ICGPolicy)}
	}
	if d.entities == 0 {
		return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{Subject: "workspace", Verdict: secsurface.VerdictNeedsEvidence,
			Evidence: []string{"the workspace has no ICG entity"}}}}
	}
	var out []secsurface.Outcome
	var lines []string
	for _, r := range d.results {
		if r.PolicyID != c.ICGPolicy {
			continue
		}
		subject := r.Env + "/" + r.EntityID
		o := secsurface.Outcome{Subject: subject, Verdict: secsurface.VerdictFail}
		switch {
		case r.Skipped || r.NotEvaluated:
			o.Verdict = secsurface.VerdictNeedsEvidence
		case r.Pass:
			o.Verdict = secsurface.VerdictPass
		}
		if r.Detail != "" {
			o.Evidence = []string{r.Detail}
		}
		out = append(out, o)
		lines = append(lines, fmt.Sprintf("%s|%t|%t|%t|%s", subject, r.Pass, r.Skipped, r.NotEvaluated, r.Detail))
	}
	if len(out) == 0 {
		return secsurface.DetectorResult{Err: fmt.Errorf("icg_policy %s: policy %q gave no result: its rule did not parse, or no entity has its type", c.ID, c.ICGPolicy)}
	}
	return secsurface.DetectorResult{Outcomes: out, Digest: digestOf(lines)}
}

// ScanFile is the Snyk result file bound to one commit.
type ScanFile struct {
	Commit string      `json:"commit"`
	Tool   string      `json:"tool"`
	Issues []ScanIssue `json:"issues"`
}

// ScanIssue is one issue of a scan. Path is the file; the issue text is not kept.
type ScanIssue struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
}

var severityRank = map[string]int{"low": 1, "medium": 2, "high": 3, "critical": 4}

type snykDetector struct{ scans ScanStore }

func (d *snykDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	if d.scans == nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("snyk %s: no scan store", c.ID)}
	}
	raw, found, err := d.scans.Get(ctx, t.Workspace, t.Commit)
	if err != nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("snyk %s: %w", c.ID, err)}
	}
	if !found {
		return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{Subject: secsurface.SubjectCommit,
			Verdict: secsurface.VerdictNeedsEvidence, Evidence: []string{"no scan result for commit " + t.Commit}}}}
	}
	var f ScanFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("snyk %s: scan file: %w", c.ID, err)}
	}
	if f.Commit != t.Commit {
		return secsurface.DetectorResult{Err: fmt.Errorf("snyk %s: the scan file is for commit %q, not %q", c.ID, f.Commit, t.Commit)}
	}
	limit := severityRank[c.Detector.Params["fail_on"]]
	var over []string
	for _, is := range f.Issues {
		r, ok := severityRank[is.Severity]
		if !ok {
			return secsurface.DetectorResult{Err: fmt.Errorf("snyk %s: issue %s has unknown severity %q", c.ID, is.ID, is.Severity)}
		}
		if r >= limit {
			over = append(over, is.Severity+" "+is.ID+" "+is.Path)
		}
	}
	sort.Strings(over)
	o := secsurface.Outcome{Subject: secsurface.SubjectCommit, Verdict: secsurface.VerdictPass,
		Evidence: []string{strconv.Itoa(len(f.Issues)) + " issues, none at or over " + c.Detector.Params["fail_on"]}}
	if len(over) > 0 {
		o.Verdict, o.Evidence = secsurface.VerdictFail, capped(over)
	}
	return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{o}, Digest: digestOf([]string{string(raw)})}
}
