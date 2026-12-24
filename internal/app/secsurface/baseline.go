package secsurfaceapp

// baseline.go — make the gate baseline of a repository from one report (CD-SECSURF-FIREBASE-PR-GATE).
// It is the inverse of secsurface.Decide: with no waivers, Decide allows the report that made the baseline.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// BaselineFromReport gives one entry for each failed subject of a critical or high check, sorted.
// A blocking check with a detector error is an error: Decide never excuses it, so no baseline can hold it.
func BaselineFromReport(r secsurface.Report) (secsurface.Baseline, error) {
	b := secsurface.Baseline{Version: secsurface.GateFileVersion, Entries: []secsurface.BaselineEntry{}}
	seen := map[secsurface.BaselineEntry]bool{}
	var errs []string
	for _, res := range r.Results {
		if res.Verdict != secsurface.VerdictFail || !secsurface.BlocksGate(res.Severity) {
			continue
		}
		if res.Error != "" {
			errs = append(errs, res.CheckID+": "+res.Error)
			continue
		}
		for _, o := range res.Outcomes {
			e := secsurface.BaselineEntry{Check: res.CheckID, Path: o.Subject}
			if o.Verdict != secsurface.VerdictFail || seen[e] {
				continue
			}
			seen[e] = true
			b.Entries = append(b.Entries, e)
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return secsurface.Baseline{}, fmt.Errorf("secsurface baseline of commit %s: fix the detector errors first: %s", r.Commit, strings.Join(errs, "; "))
	}
	sort.Slice(b.Entries, func(i, j int) bool {
		return b.Entries[i].Check+"\x00"+b.Entries[i].Path < b.Entries[j].Check+"\x00"+b.Entries[j].Path
	})
	if err := b.Validate(); err != nil {
		return secsurface.Baseline{}, fmt.Errorf("secsurface baseline of commit %s: %w", r.Commit, err)
	}
	return b, nil
}
