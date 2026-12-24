package memoryindex

import (
	"context"
	"fmt"
	"strings"
	"sync"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// DefaultMinTop3 is the retrieval that a rebuild needs when the caller gives none.
const DefaultMinTop3 = 0.9

// CurrentIndex describes the index file as it is now.
type CurrentIndex struct {
	Exists   bool
	SHA256   string
	Chars    int
	Tokens   int
	Lines    int
	Overruns []ds.Overrun
}

// Proposal describes the index that a rebuild would write. HookChars is the hook length that the fit chose, and Runway is the
// number of memories that can still be added while the hooks stay at 40 characters or more.
type Proposal struct {
	Entries   int
	Lines     int
	Chars     int
	Tokens    int
	Overruns  []ds.Overrun
	HookChars int
	Shape     ds.Shape
	Runway    int
}

// RetrievalPair compares the retrieval of the current index with the retrieval of the proposed one.
// CurrentMissing counts the memories that have no line in the current index: each one is a miss.
type RetrievalPair struct {
	Current        float64
	Proposed       float64
	Checked        int
	Skipped        int
	CurrentMissing int
}

// Report is the audit of a memory folder. Retrieval is nil unless the audit verified.
type Report struct {
	Current   CurrentIndex
	Coverage  ds.Coverage
	Proposed  Proposal
	Retrieval *RetrievalPair
}

// RebuildRequest is what a caller asks of a rebuild. Without Confirm it is a dry run.
// A MinTop3 of 0 means DefaultMinTop3. MaxDrop, when set, is the largest fall of the retrieval that the caller accepts.
type RebuildRequest struct {
	Confirm bool
	MinTop3 float64
	MaxDrop *float64
}

// Rebuild is the result of a rebuild. Gates holds the reasons that refuse a write. Unchanged means that the plan equals the index.
type Rebuild struct {
	Report    Report
	Gates     []string
	Applied   bool
	Unchanged bool
	Receipt   *ds.Receipt
}

// Service audits and rebuilds the memory index of a workspace. One rebuild writes at a time.
type Service struct {
	provider ds.FolderProvider
	embedder ds.Embedder
	opts     ds.Options
	budget   ds.Budget
	mu       sync.Mutex
}

// NewService returns a service. A nil provider or a nil embedder is an error.
func NewService(p ds.FolderProvider, e ds.Embedder, opts ds.Options, b ds.Budget) (*Service, error) {
	if p == nil || e == nil {
		return nil, fmt.Errorf("%w: the service needs a folder provider and an embedder", ds.ErrInvalid)
	}
	return &Service{provider: p, embedder: e, opts: opts, budget: b}, nil
}

type analysis struct {
	report Report
	plan   Plan
	snap   ds.Snapshot
}

func (s *Service) folder(ctx context.Context, workspaceID string) (ds.Folder, error) {
	f, err := s.provider.Folder(ctx, workspaceID)
	if err != nil {
		return ds.Folder{}, fmt.Errorf("memoryindex: find the memory folder of workspace %q: %w", workspaceID, err)
	}
	if f.Source == nil || f.Index == nil || f.Sink == nil {
		return ds.Folder{}, fmt.Errorf("%w: the folder of workspace %q is not complete", ds.ErrInvalid, workspaceID)
	}
	return f, nil
}

// Audit reads the memory folder and reports it. It writes nothing. With verify it also measures the retrieval.
func (s *Service) Audit(ctx context.Context, workspaceID string, verify bool) (Report, error) {
	f, err := s.folder(ctx, workspaceID)
	if err != nil {
		return Report{}, err
	}
	a, err := s.analyze(ctx, f, verify)
	return a.report, err
}

func (s *Service) analyze(ctx context.Context, f ds.Folder, verify bool) (analysis, error) {
	snap, err := f.Index.Index(ctx)
	if err != nil {
		return analysis{}, fmt.Errorf("memoryindex: read the index: %w", err)
	}
	reb, err := NewRebuilder(f.Source, s.opts, s.budget)
	if err != nil {
		return analysis{}, err
	}
	plan, err := reb.Plan(ctx)
	if err != nil {
		return analysis{}, err
	}
	rep := Report{
		Current:  CurrentIndex{Exists: snap.Exists, SHA256: snap.SHA256},
		Coverage: ds.Compare(plan.Entries, ds.Links(snap.Text)),
		Proposed: Proposal{Entries: len(plan.Entries), Lines: plan.Lines, Chars: plan.Chars, Tokens: plan.Tokens, Overruns: plan.Overruns,
			HookChars: plan.Options.HookChars, Shape: plan.Shape(), Runway: plan.Runway},
	}
	if snap.Exists {
		m := ds.Measure(snap.Text)
		rep.Current.Chars, rep.Current.Tokens, rep.Current.Lines = m.Chars, m.Tokens, m.Lines
		rep.Current.Overruns = ds.CheckBudget(snap.Text, s.budget)
	}
	if verify {
		proposed, err := reb.Verify(ctx, plan, s.embedder)
		if err != nil {
			return analysis{}, err
		}
		current, missing, err := s.currentRetrieval(ctx, plan.Entries, snap)
		if err != nil {
			return analysis{}, err
		}
		rep.Retrieval = &RetrievalPair{Current: current, Proposed: proposed.Top3, Checked: proposed.Checked, Skipped: proposed.Skipped, CurrentMissing: missing}
	}
	return analysis{report: rep, plan: plan, snap: snap}, nil
}

// currentRetrieval measures the retrieval of the index that is on disk. A memory with no line there is a miss.
func (s *Service) currentRetrieval(ctx context.Context, entries []ds.Entry, snap ds.Snapshot) (rate float64, missing int, err error) {
	var lines, queries []string
	total := 0
	for _, en := range entries {
		if strings.TrimSpace(en.Opening()) == "" {
			continue
		}
		total++
		line := ""
		if snap.Exists {
			line = ds.LineOf(snap.Text, en.File())
		}
		if line == "" {
			missing++
			continue
		}
		lines = append(lines, line)
		queries = append(queries, en.Opening())
	}
	if total == 0 || len(lines) == 0 {
		return 0, missing, nil
	}
	lineVecs, err := s.embedder.Embed(ctx, lines)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: embed the lines of the current index: %w", ds.ErrModelFailed, err)
	}
	queryVecs, err := s.embedder.Embed(ctx, queries)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: embed the openings: %w", ds.ErrModelFailed, err)
	}
	hits, err := ds.Top3Hits(queryVecs, lineVecs)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ds.ErrModelFailed, err)
	}
	return float64(hits) / float64(total), missing, nil
}

// gates lists the reasons that refuse a write. An empty list means that every gate passes.
func gates(rep Report, minTop3 float64, maxDrop *float64) []string {
	var out []string
	if len(rep.Proposed.Overruns) > 0 {
		parts := make([]string, 0, len(rep.Proposed.Overruns))
		tokensOver := false
		for _, o := range rep.Proposed.Overruns {
			parts = append(parts, fmt.Sprintf("%s %d, the limit is %d", o.What, o.Got, o.Max))
			tokensOver = tokensOver || o.What == "tokens"
		}
		msg := "the proposed index is over its budget (" + strings.Join(parts, "; ") + ")"
		if tokensOver && rep.Proposed.HookChars <= ds.MinHookChars {
			// The fit already used the shortest hook: no shorter hook helps, and only fewer memories fit.
			msg += fmt.Sprintf(": even the shortest hook (%d characters) needs %d tokens for %d memories, so archive or merge memories",
				ds.MinHookChars, rep.Proposed.Tokens, rep.Proposed.Entries)
		}
		out = append(out, msg)
	}
	rt := rep.Retrieval
	switch {
	case rt == nil:
		out = append(out, "the retrieval check did not run")
	case rt.Proposed < minTop3:
		out = append(out, fmt.Sprintf("the retrieval of the proposed index is %.0f%%, the minimum is %.0f%%", 100*rt.Proposed, 100*minTop3))
	}
	if rt != nil && maxDrop != nil && rt.Proposed < rt.Current-*maxDrop {
		out = append(out, fmt.Sprintf("the retrieval falls from %.0f%% to %.0f%%, more than the allowed %.0f%%", 100*rt.Current, 100*rt.Proposed, 100**maxDrop))
	}
	return out
}

// Rebuild plans the new index and checks the gates. Without Confirm it only reports. With Confirm it replaces the index
// when every gate passes, behind a version check and a verified backup. A refusal wraps ds.ErrRefused and writes nothing.
// A change of the index after the plan wraps ds.ErrConflict. The retrieval check always runs.
func (s *Service) Rebuild(ctx context.Context, workspaceID string, req RebuildRequest) (Rebuild, error) {
	if req.MinTop3 < 0 || req.MinTop3 > 1 || (req.MaxDrop != nil && (*req.MaxDrop < 0 || *req.MaxDrop > 1)) {
		return Rebuild{}, fmt.Errorf("%w: min_top3 and max_drop are shares between 0 and 1", ds.ErrInvalid)
	}
	min := req.MinTop3
	if min == 0 {
		min = DefaultMinTop3
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.folder(ctx, workspaceID)
	if err != nil {
		return Rebuild{}, err
	}
	a, err := s.analyze(ctx, f, true)
	if err != nil {
		return Rebuild{}, err
	}
	out := Rebuild{Report: a.report, Gates: gates(a.report, min, req.MaxDrop)}
	if !req.Confirm {
		return out, nil
	}
	if len(out.Gates) > 0 {
		return out, fmt.Errorf("%w: %s", ds.ErrRefused, strings.Join(out.Gates, "; "))
	}
	if a.snap.Exists && ds.Sum(a.plan.Text) == a.snap.SHA256 {
		out.Unchanged = true
		return out, nil
	}
	rec, err := f.Sink.Replace(ctx, a.plan.Text, a.snap.SHA256)
	if err != nil {
		return out, fmt.Errorf("memoryindex: replace the index: %w", err)
	}
	out.Applied, out.Receipt = true, &rec
	return out, nil
}
