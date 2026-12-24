package secsurfaceapp

// detect_firebase.go — the firebase_rules detector (CD-SECSURF-FIREBASE-PR-GATE).
// Each rules file named by a committed firebase.json is one outcome (subject = path). An unknown shape or bad JSON is an error.

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type firebaseRulesDetector struct {
	tree  TreeReader
	files []secsurface.TreeFile
}

// firebaseTarget is one rules target of one service in one firebase.json.
type firebaseTarget struct {
	config string // the firebase.json path
	index  int    // the position in an array, or -1 for an object
	rules  string // the rules path in the commit; empty when the target names no rules file
}

func (t firebaseTarget) where(service string) string {
	if t.index < 0 {
		return t.config + "#" + service
	}
	return t.config + "#" + service + "[" + strconv.Itoa(t.index) + "]"
}

func (d *firebaseRulesDetector) Detect(ctx context.Context, _ secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	if d.tree == nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("firebase_rules: no tree reader")}
	}
	service, rule := c.Detector.Params["service"], c.Detector.Params["rule"]
	byPath := make(map[string]secsurface.TreeFile, len(d.files))
	var configs []secsurface.TreeFile
	for _, f := range d.files {
		byPath[f.Path] = f
		if path.Base(f.Path) == "firebase.json" {
			configs = append(configs, f)
		}
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].Path < configs[j].Path })
	var targets []firebaseTarget
	for _, f := range configs {
		b, err := d.read(ctx, f)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("firebase_rules %s: %w", c.ID, err)}
		}
		ts, err := firebaseTargets(f.Path, b, service)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("firebase_rules %s: %w", c.ID, err)}
		}
		targets = append(targets, ts...)
	}
	if len(targets) == 0 {
		return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{Subject: secsurface.SubjectCommit, Verdict: secsurface.VerdictPass,
			Evidence: []string{fmt.Sprintf("no %s target in %d firebase.json files", service, len(configs))}}}}
	}
	var outs []secsurface.Outcome
	for _, t := range targets {
		o, err := d.judge(ctx, service, rule, t, byPath)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("firebase_rules %s: %w", c.ID, err)}
		}
		if o != nil {
			outs = append(outs, *o)
		}
	}
	return secsurface.DetectorResult{Outcomes: outs}
}

// judge gives the outcome of one target. missing_rules judges presence; the other rules judge content and skip a missing file.
func (d *firebaseRulesDetector) judge(ctx context.Context, service, rule string, t firebaseTarget, byPath map[string]secsurface.TreeFile) (*secsurface.Outcome, error) {
	f, present := byPath[t.rules]
	if rule == secsurface.RuleMissingRules {
		switch {
		case t.rules == "":
			return &secsurface.Outcome{Subject: t.where(service), Verdict: secsurface.VerdictFail, Evidence: []string{t.where(service) + ": no rules file"}}, nil
		case !present:
			return &secsurface.Outcome{Subject: t.rules, Verdict: secsurface.VerdictFail, Evidence: []string{t.where(service) + ": rules file " + t.rules + " is not in the commit"}}, nil
		}
		return &secsurface.Outcome{Subject: t.rules, Verdict: secsurface.VerdictPass, Evidence: []string{t.rules + ": present"}}, nil
	}
	if !present {
		return nil, nil // the missing_rules check of the pack fails this target
	}
	b, err := d.read(ctx, f)
	if err != nil {
		return nil, err
	}
	var hits []string
	switch rule {
	case secsurface.RuleOpenRoot:
		hits, err = rtdbOpenRoot(f.Path, b)
	case secsurface.RuleAllowIfTrue:
		hits = ruleLineHits(f.Path, b, allowIfTrue)
	case secsurface.RuleTestMode:
		hits = ruleLineHits(f.Path, b, testMode)
	default:
		return nil, fmt.Errorf("unknown rule %q", rule)
	}
	if err != nil {
		return nil, err
	}
	if len(hits) > 0 {
		return &secsurface.Outcome{Subject: f.Path, Verdict: secsurface.VerdictFail, Evidence: capped(hits)}, nil
	}
	return &secsurface.Outcome{Subject: f.Path, Verdict: secsurface.VerdictPass, Evidence: []string{f.Path + ": no " + rule}}, nil
}

func (d *firebaseRulesDetector) read(ctx context.Context, f secsurface.TreeFile) ([]byte, error) {
	if f.Size > secsurface.MaxMarkerRead {
		return nil, fmt.Errorf("%s is over the read cap of %d bytes", f.Path, secsurface.MaxMarkerRead)
	}
	return d.tree.ReadFile(ctx, f)
}

// firebaseTargets gives the targets of one service. The value is an object or an array of objects.
func firebaseTargets(config string, b []byte, service string) ([]firebaseTarget, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", config, err)
	}
	raw, ok := doc[service]
	if !ok {
		return nil, nil
	}
	var one map[string]json.RawMessage
	if json.Unmarshal(raw, &one) == nil {
		t, err := firebaseTargetOf(config, -1, one, service)
		return []firebaseTarget{t}, err
	}
	var many []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("%s: %s is not an object or an array of objects", config, service)
	}
	out := make([]firebaseTarget, 0, len(many))
	for i, m := range many {
		t, err := firebaseTargetOf(config, i, m, service)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func firebaseTargetOf(config string, index int, m map[string]json.RawMessage, service string) (firebaseTarget, error) {
	t := firebaseTarget{config: config, index: index}
	if m == nil {
		return t, fmt.Errorf("%s: %s is null", config, t.where(service))
	}
	raw, ok := m["rules"]
	if !ok {
		return t, nil
	}
	var rel string
	if err := json.Unmarshal(raw, &rel); err != nil || strings.TrimSpace(rel) == "" {
		return t, fmt.Errorf("%s: %s rules is not a file path", config, t.where(service))
	}
	p := path.Clean(path.Join(path.Dir(config), rel))
	if path.IsAbs(rel) || p == ".." || strings.HasPrefix(p, "../") {
		return t, fmt.Errorf("%s: %s rules path %q is outside the repository", config, t.where(service), rel)
	}
	t.rules = p
	return t, nil
}
