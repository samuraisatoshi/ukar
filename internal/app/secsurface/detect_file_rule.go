package secsurfaceapp

// detect_file_rule.go — the file_rule detector: a regex or a JSON key path over committed files (CD-SECSURF-EVALUATOR).
// The evidence is path:line or path, never the matched text, so a secret check never copies the secret.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// maxEvidence caps the evidence lines of one outcome.
const maxEvidence = 50

type fileRuleDetector struct {
	tree  TreeReader
	files []secsurface.TreeFile
}

func (d *fileRuleDetector) Detect(ctx context.Context, _ secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	if d.tree == nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("file_rule: no tree reader")}
	}
	p := c.Detector.Params
	var re *regexp.Regexp
	if p["regex"] != "" {
		var err error
		if re, err = regexp.Compile(p["regex"]); err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("file_rule %s: regex: %w", c.ID, err)}
		}
	}
	var hits, oversize []string
	scanned := 0
	for _, f := range d.files {
		if !secsurface.MatchGlob(p["glob"], f.Path) {
			continue
		}
		if f.Size > secsurface.MaxMarkerRead {
			oversize = append(oversize, f.Path+": over the read cap")
			continue
		}
		b, err := d.tree.ReadFile(ctx, f)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("file_rule %s: %w", c.ID, err)}
		}
		scanned++
		if re != nil {
			hits = append(hits, regexHits(re, f.Path, b)...)
			continue
		}
		ok, err := jsonKeyHolds(b, p["json_key"], p["json_equals"], hasKey(p, "json_equals"))
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("file_rule %s: %s: %w", c.ID, f.Path, err)}
		}
		if ok {
			hits = append(hits, f.Path)
		}
	}
	return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{fileOutcome(p["mode"], hits, oversize, scanned)}}
}

func fileOutcome(mode string, hits, oversize []string, scanned int) secsurface.Outcome {
	o := secsurface.Outcome{Subject: secsurface.SubjectCommit}
	matched := len(hits) > 0
	switch {
	case mode == secsurface.ModeForbid && matched:
		o.Verdict, o.Evidence = secsurface.VerdictFail, capped(hits)
	case mode == secsurface.ModeRequire && matched:
		o.Verdict, o.Evidence = secsurface.VerdictPass, capped(hits)
	case len(oversize) > 0:
		o.Verdict, o.Evidence = secsurface.VerdictNeedsEvidence, capped(oversize)
	case mode == secsurface.ModeForbid:
		o.Verdict, o.Evidence = secsurface.VerdictPass, []string{fmt.Sprintf("no match in %d files", scanned)}
	default:
		o.Verdict, o.Evidence = secsurface.VerdictFail, []string{fmt.Sprintf("no match in %d files; the rule requires one", scanned)}
	}
	return o
}

func regexHits(re *regexp.Regexp, path string, b []byte) []string {
	var out []string
	for i, line := range bytes.Split(b, []byte("\n")) {
		if re.Match(line) {
			out = append(out, path+":"+strconv.Itoa(i+1))
		}
	}
	return out
}

// jsonKeyHolds walks a dotted key path. With equals set, the value must equal it (a string, or the JSON text of a non-string).
func jsonKeyHolds(b []byte, key, equals string, withEquals bool) (bool, error) {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return false, fmt.Errorf("not valid JSON: %w", err)
	}
	for _, part := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return false, nil
		}
		if v, ok = m[part]; !ok {
			return false, nil
		}
	}
	if !withEquals {
		return true, nil
	}
	if s, ok := v.(string); ok {
		return s == equals, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return false, fmt.Errorf("value of %s: %w", key, err)
	}
	return string(raw) == equals, nil
}

func hasKey(m map[string]string, k string) bool { _, ok := m[k]; return ok }

func capped(xs []string) []string {
	if len(xs) <= maxEvidence {
		return xs
	}
	return append(append([]string(nil), xs[:maxEvidence]...), fmt.Sprintf("and %d more", len(xs)-maxEvidence))
}
