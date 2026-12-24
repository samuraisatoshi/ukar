package secsurface

// engine.go — run the checks of the active packs and build a deterministic report (CD-SECSURF-EVALUATOR).
// The verdict invariants live here, not in the detectors. Rules: obsidian-vault/12-Scope-Docs/CD-SECSURF-EVALUATOR.md.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
)

// SubjectCommit is the subject of a detector that judges the whole commit.
const SubjectCommit = "commit"

// Target is the workspace commit under evaluation. Commit is a full commit id.
type Target struct {
	Workspace string
	Commit    string
}

// Outcome is the verdict of a detector on one subject (the commit or an entity id).
type Outcome struct {
	Subject  string   `json:"subject"`
	Verdict  Verdict  `json:"verdict"`
	Evidence []string `json:"evidence,omitempty"`
}

// DetectorResult is what a detector gives. Digest is a stable digest of the data that it read.
type DetectorResult struct {
	Outcomes []Outcome
	Digest   string
	Err      error
}

// CheckDetector judges one check. It must not write any state.
type CheckDetector interface {
	Detect(ctx context.Context, t Target, c Check) DetectorResult
}

// CheckResult is the verdict of one check.
type CheckResult struct {
	CheckID  string       `json:"check_id"`
	Pack     string       `json:"pack"`
	Severity Severity     `json:"severity"`
	Kind     DetectorKind `json:"detector"`
	Verdict  Verdict      `json:"verdict"`
	Error    string       `json:"error,omitempty"`
	Fix      string       `json:"fix,omitempty"`
	Outcomes []Outcome    `json:"outcomes,omitempty"`
}

// Summary counts the verdicts. Clean needs at least one result, and no fail, needs_evidence, finding or skipped file.
type Summary struct {
	Pass          int  `json:"pass"`
	Fail          int  `json:"fail"`
	NeedsEvidence int  `json:"needs_evidence"`
	CriticalFail  int  `json:"critical_fail"`
	Findings      int  `json:"findings"`
	SkippedFiles  int  `json:"skipped_files"`
	Clean         bool `json:"clean"`
}

// Report is the full evaluation. It holds no time stamp, so equal inputs give equal bytes.
type Report struct {
	Key          string        `json:"key"`
	Workspace    string        `json:"workspace"`
	Commit       string        `json:"commit"`
	RulesHash    string        `json:"rules_hash"`
	TBoxHash     string        `json:"tbox_hash"`
	InputsHash   string        `json:"inputs_hash"`
	EvidenceHash string        `json:"evidence_hash"`
	Summary      Summary       `json:"summary"`
	Active       []ActivePack  `json:"active"`
	Findings     []Finding     `json:"findings"`
	Results      []CheckResult `json:"results"`
}

// Run evaluates every check of the active packs. A missing detector, a detector error, a
// verdict outside pass, fail and needs_evidence, or no outcome never gives pass.
func Run(ctx context.Context, t Target, rs RuleSet, res Resolution, packs []Pack, detectors map[DetectorKind]CheckDetector) (Report, error) {
	if t.Workspace == "" || t.Commit == "" || t.Commit != res.Commit {
		return Report{}, fmt.Errorf("%w: run: target %+v does not match the resolution commit %q", ErrPackInvalid, t, res.Commit)
	}
	key, err := rs.ReportKeyFor(t.Workspace, t.Commit)
	if err != nil {
		return Report{}, err
	}
	active := map[string]bool{}
	for _, a := range res.Active {
		active[a.ID] = true
	}
	var checks []Check
	for _, p := range packs {
		if !active[p.ID] {
			continue
		}
		for _, id := range sortedKeys(p.Checks) {
			c := p.Checks[id]
			c.ID, c.Pack = id, p.ID
			checks = append(checks, c)
		}
	}
	sort.Slice(checks, func(i, j int) bool { return checks[i].ID < checks[j].ID })
	rep := Report{Workspace: t.Workspace, Commit: t.Commit, RulesHash: key.PackHash, TBoxHash: key.TBoxHash,
		InputsHash: res.InputsHash, Active: res.Active, Findings: res.Findings, Results: []CheckResult{}}
	digests := sha256.New()
	for _, c := range checks {
		r, digest := judge(ctx, t, c, detectors[c.Detector.Kind])
		fmt.Fprintf(digests, "%s\x00%s\x00", c.ID, digest)
		rep.Results = append(rep.Results, r)
	}
	rep.EvidenceHash = hex.EncodeToString(digests.Sum(nil))
	rep.Key = key.String() + "#" + rep.InputsHash + "#" + rep.EvidenceHash
	rep.Summary = summarize(rep.Results, len(res.Findings), res.SkippedFiles)
	if rep.Findings == nil {
		rep.Findings = []Finding{}
	}
	return rep, nil
}

func judge(ctx context.Context, t Target, c Check, d CheckDetector) (CheckResult, string) {
	r := CheckResult{CheckID: c.ID, Pack: c.Pack, Severity: c.Severity, Kind: c.Detector.Kind, Fix: c.Fix}
	if d == nil {
		r.Verdict, r.Error = VerdictFail, fmt.Sprintf("no detector for kind %s", c.Detector.Kind)
		return r, ""
	}
	out := d.Detect(ctx, t, c)
	r.Outcomes = normalize(out.Outcomes, c.Detector.Kind)
	switch {
	case out.Err != nil:
		r.Verdict, r.Error = VerdictFail, out.Err.Error()
	case len(r.Outcomes) == 0:
		r.Verdict, r.Error = VerdictNeedsEvidence, "the detector judged no subject"
	default:
		r.Verdict = worst(r.Outcomes)
	}
	return r, out.Digest
}

// normalize sorts the outcomes, refuses a verdict this engine cannot give, and keeps an attestation from passing.
func normalize(in []Outcome, kind DetectorKind) []Outcome {
	out := make([]Outcome, 0, len(in))
	for _, o := range in {
		o.Evidence = append([]string(nil), o.Evidence...)
		sort.Strings(o.Evidence)
		switch o.Verdict {
		case VerdictPass, VerdictFail, VerdictNeedsEvidence:
		default:
			o.Evidence = append(o.Evidence, fmt.Sprintf("verdict %q is not allowed here", o.Verdict))
			o.Verdict = VerdictFail
		}
		if kind == DetectorAttestation && o.Verdict == VerdictPass {
			o.Verdict = VerdictNeedsEvidence
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Subject < out[j].Subject })
	return out
}

func rank(v Verdict) int {
	switch v {
	case VerdictPass:
		return 0
	case VerdictNeedsEvidence:
		return 1
	default:
		return 2
	}
}

func worst(os []Outcome) Verdict {
	w := VerdictPass
	for _, o := range os {
		if rank(o.Verdict) > rank(w) {
			w = o.Verdict
		}
	}
	return w
}

func summarize(rs []CheckResult, findings, skipped int) Summary {
	s := Summary{Findings: findings, SkippedFiles: skipped}
	for _, r := range rs {
		switch r.Verdict {
		case VerdictPass:
			s.Pass++
		case VerdictNeedsEvidence:
			s.NeedsEvidence++
		default:
			s.Fail++
			if r.Severity == SeverityCritical {
				s.CriticalFail++
			}
		}
	}
	s.Clean = len(rs) > 0 && s.Fail == 0 && s.NeedsEvidence == 0 && findings == 0 && skipped == 0
	return s
}
