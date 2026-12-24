package secsurfaceapp

// detect_attack_path.go — the attack_path detector: it picks the infra or the code graph of a check (CD-SECSURF-ATTACK-PATHS).

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type attackPathDetector struct {
	infra secsurface.CheckDetector
	code  secsurface.CheckDetector
}

func (d attackPathDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	graph, _, err := secsurface.AttackPathParams(c.Detector.Params)
	if err != nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("attack_path %s: %w", c.ID, err)}
	}
	if graph == secsurface.AttackGraphInfra {
		return d.infra.Detect(ctx, t, c)
	}
	return d.code.Detect(ctx, t, c)
}

// cweOf gives the CWE ids of the check refs, such as CWE-306, joined with commas.
func cweOf(c secsurface.Check) string {
	var ids []string
	for _, r := range c.Refs {
		if id, ok := strings.CutPrefix(r, "cwe/"); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "no CWE ref"
	}
	return strings.Join(ids, ",")
}

// pathEvidence writes each open path as one evidence line, with the CWE ids of the check.
func pathEvidence(c secsurface.Check, s secsurface.PathSearch, label func(string) string) []string {
	cwe := cweOf(c)
	out := make([]string, 0, len(s.Paths)+1)
	for _, p := range s.Paths {
		names := make([]string, len(p.Nodes))
		for i, n := range p.Nodes {
			names[i] = label(n)
		}
		out = append(out, fmt.Sprintf("path (%s): %s", cwe, strings.Join(names, " -> ")))
	}
	if s.Truncated {
		out = append(out, "truncated: the depth limit stopped the search, so a longer path is not excluded")
	}
	return out
}

// noEntryOutcome is the outcome of a graph with no entry that reaches a sink.
func noEntryOutcome(why string) []secsurface.Outcome {
	return []secsurface.Outcome{{Subject: secsurface.SubjectCommit, Verdict: secsurface.VerdictPass, Evidence: []string{why}}}
}

// noDataOutcome is the outcome of a workspace with no graph data: missing data is never a pass.
func noDataOutcome(why string) []secsurface.Outcome {
	return []secsurface.Outcome{{Subject: secsurface.SubjectCommit, Verdict: secsurface.VerdictNeedsEvidence, Evidence: []string{why}}}
}
