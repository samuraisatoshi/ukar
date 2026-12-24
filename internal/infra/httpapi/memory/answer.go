package memoryhttp

import (
	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// maxNames is the most file names that an answer lists. The count of all of them comes with the list.
const maxNames = 20

// The answers hold file names and numbers only. They never hold the text of a memory or of the index.

type overrunDTO struct {
	What string `json:"what"`
	Got  int    `json:"got"`
	Max  int    `json:"max"`
}

type currentDTO struct {
	Exists   bool         `json:"exists"`
	Version  string       `json:"version"`
	Chars    int          `json:"chars"`
	Tokens   int          `json:"tokens"`
	Lines    int          `json:"lines"`
	Overruns []overrunDTO `json:"overruns"`
}

type coverageDTO struct {
	Missing      []string `json:"missing"`
	MissingTotal int      `json:"missing_total"`
	MissingShown int      `json:"missing_shown"`
	Broken       []string `json:"broken"`
	BrokenTotal  int      `json:"broken_total"`
	BrokenShown  int      `json:"broken_shown"`
}

// proposedDTO describes the index that a rebuild would write. HookChars is the hook length that the fit chose, Shape is plain or link,
// and Runway is the number of memories that can still be added while the hooks stay at 40 characters or more.
type proposedDTO struct {
	Entries   int          `json:"entries"`
	Lines     int          `json:"lines"`
	Chars     int          `json:"chars"`
	Tokens    int          `json:"tokens"`
	Overruns  []overrunDTO `json:"overruns"`
	HookChars int          `json:"hook_chars"`
	Shape     string       `json:"shape"`
	Runway    int          `json:"runway"`
}

type retrievalDTO struct {
	CurrentTop3    float64 `json:"current_top3"`
	ProposedTop3   float64 `json:"proposed_top3"`
	Checked        int     `json:"checked"`
	Skipped        int     `json:"skipped"`
	CurrentMissing int     `json:"current_missing"`
}

type auditAnswer struct {
	Current   currentDTO    `json:"current"`
	Coverage  coverageDTO   `json:"coverage"`
	Proposed  proposedDTO   `json:"proposed"`
	Retrieval *retrievalDTO `json:"retrieval,omitempty"`
}

type receiptDTO struct {
	BackupPath   string `json:"backup_path"`
	BackupSHA256 string `json:"backup_sha256"`
	NewSHA256    string `json:"new_sha256"`
	Bytes        int    `json:"bytes"`
}

// rebuildAnswer is the answer of memory.index-rebuild. Mode is dry_run, applied, unchanged, refused or conflict.
// GatesPass tells a dry run whether the same call with confirm true would write.
type rebuildAnswer struct {
	Mode      string       `json:"mode"`
	GatesPass bool         `json:"gates_pass"`
	Gates     []string     `json:"gates"`
	Report    *auditAnswer `json:"report,omitempty"`
	Receipt   *receiptDTO  `json:"receipt,omitempty"`
	Error     string       `json:"error,omitempty"`
}

func overrunsOf(in []ds.Overrun) []overrunDTO {
	out := make([]overrunDTO, 0, len(in))
	for _, o := range in {
		out = append(out, overrunDTO{What: o.What, Got: o.Got, Max: o.Max})
	}
	return out
}

// capped gives at most maxNames names, never a null list.
func capped(in []string) []string {
	if len(in) > maxNames {
		in = in[:maxNames]
	}
	return append([]string{}, in...)
}

func auditOf(r app.Report) auditAnswer {
	out := auditAnswer{
		Current: currentDTO{Exists: r.Current.Exists, Version: r.Current.SHA256, Chars: r.Current.Chars, Tokens: r.Current.Tokens,
			Lines: r.Current.Lines, Overruns: overrunsOf(r.Current.Overruns)},
		Coverage: coverageDTO{Missing: capped(r.Coverage.Missing), MissingTotal: len(r.Coverage.Missing),
			Broken: capped(r.Coverage.Broken), BrokenTotal: len(r.Coverage.Broken)},
		Proposed: proposedDTO{Entries: r.Proposed.Entries, Lines: r.Proposed.Lines, Chars: r.Proposed.Chars, Tokens: r.Proposed.Tokens,
			Overruns: overrunsOf(r.Proposed.Overruns), HookChars: r.Proposed.HookChars, Shape: string(r.Proposed.Shape), Runway: r.Proposed.Runway},
	}
	out.Coverage.MissingShown, out.Coverage.BrokenShown = len(out.Coverage.Missing), len(out.Coverage.Broken)
	if rt := r.Retrieval; rt != nil {
		out.Retrieval = &retrievalDTO{CurrentTop3: rt.Current, ProposedTop3: rt.Proposed, Checked: rt.Checked, Skipped: rt.Skipped, CurrentMissing: rt.CurrentMissing}
	}
	return out
}

func gatesOf(g []string) []string { return append([]string{}, g...) }

// rebuildOf is the answer of a call that did not fail.
func rebuildOf(res app.Rebuild) rebuildAnswer {
	rep := auditOf(res.Report)
	out := rebuildAnswer{Mode: "dry_run", GatesPass: len(res.Gates) == 0, Gates: gatesOf(res.Gates), Report: &rep}
	switch {
	case res.Applied:
		out.Mode = "applied"
		if rc := res.Receipt; rc != nil {
			out.Receipt = &receiptDTO{BackupPath: rc.BackupPath, BackupSHA256: rc.BackupSHA256, NewSHA256: rc.NewSHA256, Bytes: rc.Bytes}
		}
	case res.Unchanged:
		out.Mode = "unchanged"
	}

	return out
}

// refusalOf is the answer of a call that the gates or the version check stopped. Nothing was written.
func refusalOf(res app.Rebuild, err error) rebuildAnswer {
	out := rebuildAnswer{Mode: "conflict", Gates: gatesOf(res.Gates), Error: err.Error()}
	if len(res.Gates) > 0 {
		out.Mode = "refused"
	}
	if res.Report.Proposed.Entries > 0 {
		rep := auditOf(res.Report)
		out.Report = &rep
	}
	return out
}
