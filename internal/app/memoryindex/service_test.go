package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

type memIndex struct {
	snap ds.Snapshot
	err  error
}

func (m memIndex) Index(context.Context) (ds.Snapshot, error) { return m.snap, m.err }

type recSink struct {
	mu       sync.Mutex
	texts    []string
	expected []string
	rec      ds.Receipt
	err      error
	delay    time.Duration
	active   atomic.Int32
	maxSeen  atomic.Int32
}

func (s *recSink) Replace(_ context.Context, text, expected string) (ds.Receipt, error) {
	n := s.active.Add(1)
	defer s.active.Add(-1)
	for {
		m := s.maxSeen.Load()
		if n <= m || s.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(s.delay)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.texts = append(s.texts, text)
	s.expected = append(s.expected, expected)
	return s.rec, s.err
}

func (s *recSink) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.texts)
}

type provider struct {
	f     ds.Folder
	err   error
	calls atomic.Int32
}

func (p *provider) Folder(context.Context, string) (ds.Folder, error) {
	p.calls.Add(1)
	return p.f, p.err
}

// setup gives a service over the entries, with the index text as the current index. An empty text is a missing index.
func setup(t *testing.T, entries []ds.Entry, current string, emb ds.Embedder, b ds.Budget) (*Service, *recSink, *provider) {
	t.Helper()
	snap := ds.Snapshot{}
	if current != "" {
		snap = ds.SnapshotOf(current)
	}
	sink := &recSink{rec: ds.Receipt{BackupPath: "/archive/MEMORY-1.md", BackupSHA256: "b1", NewSHA256: "n1", Bytes: 7}}
	p := &provider{f: ds.Folder{Source: fakeSource{entries: entries}, Index: memIndex{snap: snap}, Sink: sink}}
	s, err := NewService(p, emb, ds.DefaultOptions(), b)
	if err != nil {
		t.Fatal(err)
	}
	return s, sink, p
}

const oldIndex = "# Memory index\n\n- [alpha](feedback-alpha.md) — trains\n- [bravo](feedback-bravo.md) — boats\n- [ghost](feedback-ghost.md) — gone\n- [self](MEMORY.md)\n"

func sixEntries(t *testing.T) []ds.Entry {
	t.Helper()
	var out []ds.Entry
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		out = append(out, entry(t, "feedback-"+n, n+" description", "opening of "+n))
	}
	return out
}

// weakF finds the memory f with a rate of 5 of 6: five lines score above the line of f. A line with GOOD in it is a perfect hit.
func weakF(s string) []float64 {
	switch {
	case strings.Contains(s, "GOOD"):
		return []float64{1, 0}
	case strings.Contains(s, "opening of f"):
		return []float64{1, 0}
	case strings.Contains(s, "feedback-f.md"), strings.Contains(s, "opening of"):
		return []float64{0, 1}
	}
	return []float64{1, 0}
}

const goodForSix = "# Memory index\n\n- [a](feedback-a.md) — a\n- [b](feedback-b.md) — b\n- [c](feedback-c.md) — c\n- [d](feedback-d.md) — d\n- [e](feedback-e.md) — e\n- [f](feedback-f.md) — GOOD\n"

func TestNewServiceNeedsAProviderAndAnEmbedder(t *testing.T) {
	if _, err := NewService(nil, &fakeEmbedder{}, ds.DefaultOptions(), ds.Budget{}); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no provider: error = %v", err)
	}
	if _, err := NewService(&provider{}, nil, ds.DefaultOptions(), ds.Budget{}); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no embedder: error = %v", err)
	}
}

func TestAuditReportsTheCurrentIndexTheCoverageAndTheProposal(t *testing.T) {
	emb := &fakeEmbedder{vec: keywordVec}
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, emb, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", false)
	if err != nil {
		t.Fatal(err)
	}
	m := ds.Measure(oldIndex)
	c := rep.Current
	if !c.Exists || c.SHA256 != ds.Sum(oldIndex) || c.Chars != m.Chars || c.Tokens != m.Tokens || c.Lines != m.Lines || len(c.Overruns) != 0 {
		t.Fatalf("current = %+v, want the measures of the old index", c)
	}
	if fmt.Sprint(rep.Coverage.Missing) != "[feedback-charlie.md feedback-delta.md feedback-echo.md]" || fmt.Sprint(rep.Coverage.Broken) != "[feedback-ghost.md]" {
		t.Fatalf("coverage = %+v: want 3 missing and the ghost link broken, and no complaint about the link to MEMORY.md", rep.Coverage)
	}
	if rep.Proposed.Entries != 5 || rep.Proposed.Lines == 0 || rep.Proposed.Tokens == 0 || rep.Retrieval != nil {
		t.Fatalf("proposed = %+v, retrieval = %v", rep.Proposed, rep.Retrieval)
	}
	if emb.calls != 0 || sink.calls() != 0 {
		t.Fatalf("embed calls %d, writes %d: an audit without verify uses no model and writes nothing", emb.calls, sink.calls())
	}
}

func TestAuditWithVerifyComparesTheRetrievalOfTheCurrentAndTheProposedIndex(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", true)
	if err != nil || rep.Retrieval == nil {
		t.Fatalf("report = %+v, error = %v", rep, err)
	}
	r := *rep.Retrieval
	if r.Proposed != 1 || r.Current != 0.4 || r.CurrentMissing != 3 || r.Checked != 5 || r.Skipped != 0 {
		t.Fatalf("retrieval = %+v, want proposed 1, current 2 of 5 and 3 missing", r)
	}
	if sink.calls() != 0 {
		t.Fatal("an audit wrote the index")
	}
}

func TestAuditOfAMissingIndexCountsEveryMemoryAsMissing(t *testing.T) {
	emb := &fakeEmbedder{vec: keywordVec}
	s, _, _ := setup(t, fiveEntries(t), "", emb, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", true)
	if err != nil || rep.Current.Exists || rep.Current.Chars != 0 || rep.Current.SHA256 != "" {
		t.Fatalf("current = %+v, error = %v", rep.Current, err)
	}
	if len(rep.Coverage.Missing) != 5 || len(rep.Coverage.Broken) != 0 || rep.Retrieval.Current != 0 || rep.Retrieval.CurrentMissing != 5 || emb.calls != 2 {
		t.Fatalf("coverage = %+v, retrieval = %+v, embed calls %d: want 5 missing, current 0, and only the 2 calls of the proposed index", rep.Coverage, rep.Retrieval, emb.calls)
	}
}

func TestAuditOfAnIndexWithNoLinksDoesNotEmbedTheCurrentLines(t *testing.T) {
	emb := &fakeEmbedder{vec: keywordVec}
	s, _, _ := setup(t, fiveEntries(t), "# nothing here\n", emb, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", true)
	if err != nil || rep.Retrieval.Current != 0 || rep.Retrieval.CurrentMissing != 5 || emb.calls != 2 {
		t.Fatalf("retrieval = %+v, embed calls %d, error = %v", rep.Retrieval, emb.calls, err)
	}
}

func TestAuditLeavesAMemoryWithNoOpeningOutOfBothRates(t *testing.T) {
	entries := append(fiveEntries(t), entry(t, "feedback-foxtrot", "foxtrot topic about ships", ""))
	current := "- [alpha](feedback-alpha.md) — trains\n- [bravo](feedback-bravo.md) — boats\n- [charlie](feedback-charlie.md) — planes\n- [delta](feedback-delta.md) — cars\n- [echo](feedback-echo.md) — bikes\n- [foxtrot](feedback-foxtrot.md) — ships\n"
	s, _, _ := setup(t, entries, current, &fakeEmbedder{vec: keywordVec}, ds.Budget{})
	rep, err := s.Audit(context.Background(), "WS", true)
	r := rep.Retrieval
	if err != nil || r.Checked != 5 || r.Skipped != 1 || r.Current != 1 || r.CurrentMissing != 0 {
		t.Fatalf("retrieval = %+v, error = %v: want 5 checked, 1 skipped, current 1 and none missing", r, err)
	}
}

func TestAuditReturnsNamesAndNumbersNotMemoryText(t *testing.T) {
	s, _, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", true)
	if err != nil {
		t.Fatal(err)
	}
	dump := fmt.Sprintf("%+v", rep)
	for _, secret := range []string{"trains run on rails", "boats float on water", "alpha topic about trains", "one line for each memory"} {
		if strings.Contains(strings.ToLower(dump), secret) {
			t.Errorf("the report holds memory text %q: %s", secret, dump)
		}
	}
}

func TestAuditErrorsKeepTheirCauseAndTheirKind(t *testing.T) {
	cause := errors.New("disk gone")
	good := func() (*Service, *recSink, *provider) {
		return setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	}
	t.Run("the provider fails", func(t *testing.T) {
		s, _, p := good()
		p.err = fmt.Errorf("%w: no folder", ds.ErrNoMemory)
		if _, err := s.Audit(context.Background(), "WS", false); !errors.Is(err, ds.ErrNoMemory) || !strings.Contains(err.Error(), `workspace "WS"`) {
			t.Fatalf("error = %v, want ErrNoMemory with the workspace", err)
		}
	})
	t.Run("the folder is not complete", func(t *testing.T) {
		s, _, p := good()
		p.f.Sink = nil
		if _, err := s.Audit(context.Background(), "WS", false); !errors.Is(err, ds.ErrInvalid) {
			t.Fatalf("error = %v, want ErrInvalid", err)
		}
	})
	t.Run("the index cannot be read", func(t *testing.T) {
		s, _, p := good()
		p.f.Index = memIndex{err: cause}
		if _, err := s.Audit(context.Background(), "WS", false); !errors.Is(err, cause) || !strings.Contains(err.Error(), "read the index") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("the topic files cannot be read", func(t *testing.T) {
		s, _, p := good()
		p.f.Source = fakeSource{err: cause}
		if _, err := s.Audit(context.Background(), "WS", false); !errors.Is(err, cause) || !strings.Contains(err.Error(), "read the topic files") {
			t.Fatalf("error = %v", err)
		}
	})
	for call := 1; call <= 4; call++ { // the lines and the openings of the proposed index, then the same for the current index
		t.Run(fmt.Sprintf("the model fails at call %d", call), func(t *testing.T) {
			s, _, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec, errAt: call}, ds.DefaultBudget())
			if _, err := s.Audit(context.Background(), "WS", true); !errors.Is(err, ds.ErrModelFailed) {
				t.Fatalf("error = %v, want ErrModelFailed", err)
			}
		})
	}
}

func TestRebuildWithoutConfirmIsADryRun(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{})
	if err != nil || res.Applied || res.Unchanged || res.Receipt != nil || len(res.Gates) != 0 || res.Report.Retrieval == nil {
		t.Fatalf("result = %+v, error = %v: a dry run reports and changes nothing", res, err)
	}
	if sink.calls() != 0 {
		t.Fatal("a dry run wrote the index")
	}
}

func TestRebuildDryRunWithFailingGatesReturnsThemWithoutAnError(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.Budget{MaxTokens: 5})
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{})
	if err != nil || len(res.Gates) != 1 || !strings.Contains(res.Gates[0], "over its budget") || !strings.Contains(res.Gates[0], "tokens") {
		t.Fatalf("gates = %v, error = %v", res.Gates, err)
	}
	if sink.calls() != 0 {
		t.Fatal("a dry run wrote the index")
	}
}

func TestRebuildConfirmWritesThePlanWithTheVersionItWasMadeFrom(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if err != nil || !res.Applied || res.Unchanged || len(res.Gates) != 0 {
		t.Fatalf("result = %+v, error = %v", res, err)
	}
	want := ds.Render(fiveEntries(t), ds.DefaultOptions())
	if len(sink.texts) != 1 || sink.texts[0] != want || sink.expected[0] != ds.Sum(oldIndex) {
		t.Fatalf("the sink got %d writes, text equal to the plan: %v, version %q", len(sink.texts), len(sink.texts) == 1 && sink.texts[0] == want, sink.expected)
	}
	if res.Receipt == nil || res.Receipt.BackupPath != "/archive/MEMORY-1.md" || res.Receipt.Bytes != 7 {
		t.Fatalf("receipt = %+v: want the receipt of the sink", res.Receipt)
	}
}

func TestRebuildConfirmOnAMissingIndexPlansOnTheEmptyVersion(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), "", &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if err != nil || !res.Applied || len(sink.expected) != 1 || sink.expected[0] != "" {
		t.Fatalf("result = %+v, error = %v, versions %q: want a write against the empty version", res, err, sink.expected)
	}
}

func TestRebuildConfirmOfAnIndexThatIsAlreadyRightWritesNothing(t *testing.T) {
	current := ds.Render(fiveEntries(t), ds.DefaultOptions())
	s, sink, _ := setup(t, fiveEntries(t), current, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if err != nil || !res.Unchanged || res.Applied || res.Receipt != nil || sink.calls() != 0 {
		t.Fatalf("result = %+v, error = %v, writes %d: the same text must not make a backup", res, err, sink.calls())
	}
}

func TestRebuildConfirmRefusesAndWritesNothingWhenAGateFails(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.Budget{MaxTokens: 5})
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if !errors.Is(err, ds.ErrRefused) || len(res.Gates) != 1 || res.Applied || res.Report.Proposed.Entries != 5 {
		t.Fatalf("result = %+v, error = %v: want ErrRefused with the gate and the report", res, err)
	}
	if sink.calls() != 0 {
		t.Fatal("a refused rebuild wrote the index")
	}
}

func TestRebuildRetrievalBelowTheMinimumRefusesAndTheDefaultMinimumIs90(t *testing.T) {
	s, sink, _ := setup(t, sixEntries(t), goodForSix, &fakeEmbedder{vec: weakF}, ds.Budget{})
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if !errors.Is(err, ds.ErrRefused) || len(res.Gates) != 1 || !strings.Contains(res.Gates[0], "83%") || !strings.Contains(res.Gates[0], "minimum is 90%") {
		t.Fatalf("gates = %v, error = %v: want a refusal at 83%% against the default 90%%", res.Gates, err)
	}
	if sink.calls() != 0 {
		t.Fatal("a refused rebuild wrote the index")
	}
	low := 0.8
	res, err = s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true, MinTop3: low})
	if err != nil || !res.Applied || sink.calls() != 1 {
		t.Fatalf("result = %+v, error = %v: with a minimum of 80%% the same plan passes", res, err)
	}
}

func TestRebuildMaxDropRefusesAFallOfTheRetrieval(t *testing.T) {
	s, sink, _ := setup(t, sixEntries(t), goodForSix, &fakeEmbedder{vec: weakF}, ds.Budget{})
	for _, tc := range []struct {
		name    string
		maxDrop *float64
		refused bool
	}{{"none", nil, false}, {"loose", ptr(0.2), false}, {"tight", ptr(0.05), true}} {
		res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{MinTop3: 0.8, MaxDrop: tc.maxDrop})
		if err != nil || res.Report.Retrieval.Current != 1 {
			t.Fatalf("%s: current = %+v, error = %v: want a current retrieval of 100%%", tc.name, res.Report.Retrieval, err)
		}
		has := len(res.Gates) == 1 && strings.Contains(res.Gates[0], "falls from 100% to 83%")
		if has != tc.refused || (!tc.refused && len(res.Gates) != 0) {
			t.Errorf("%s: gates = %v, want a fall gate: %v", tc.name, res.Gates, tc.refused)
		}
	}
	if sink.calls() != 0 {
		t.Fatal("a dry run wrote the index")
	}
}

func ptr(f float64) *float64 { return &f }

func TestRebuildSharesMustBeBetween0And1(t *testing.T) {
	s, _, p := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	for name, req := range map[string]RebuildRequest{
		"min below 0": {MinTop3: -0.1}, "min above 1": {MinTop3: 1.5}, "drop below 0": {MaxDrop: ptr(-0.1)}, "drop above 1": {MaxDrop: ptr(1.1)},
	} {
		if _, err := s.Rebuild(context.Background(), "WS", req); !errors.Is(err, ds.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	if p.calls.Load() != 0 {
		t.Fatal("a bad request reached the folder")
	}
}

func TestRebuildReturnsAConflictOfTheSinkWithTheReport(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	sink.err = fmt.Errorf("%w: changed", ds.ErrConflict)
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if !errors.Is(err, ds.ErrConflict) || res.Applied || res.Receipt != nil || res.Report.Proposed.Entries != 5 {
		t.Fatalf("result = %+v, error = %v: want ErrConflict, nothing applied, and the report", res, err)
	}
}

func TestRebuildFolderAndModelErrors(t *testing.T) {
	s, _, p := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	p.err = fmt.Errorf("%w: none", ds.ErrNoMemory)
	if _, err := s.Rebuild(context.Background(), "WS", RebuildRequest{}); !errors.Is(err, ds.ErrNoMemory) {
		t.Fatalf("folder error = %v", err)
	}
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec, errAt: 1}, ds.DefaultBudget())
	if _, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true}); !errors.Is(err, ds.ErrModelFailed) || sink.calls() != 0 {
		t.Fatalf("model error = %v, writes %d: want ErrModelFailed and no write", err, sink.calls())
	}
}

func TestGatesSaysSoWhenTheRetrievalCheckDidNotRun(t *testing.T) {
	g := gates(Report{}, DefaultMinTop3, nil)
	if len(g) != 1 || !strings.Contains(g[0], "did not run") {
		t.Fatalf("gates = %v", g)
	}
}

func TestRebuildAllowsOneWriterAtATime(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	sink.delay = 15 * time.Millisecond
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if sink.maxSeen.Load() != 1 || sink.calls() != 8 {
		t.Fatalf("at most %d writers at the same time, %d writes: want 1 and 8", sink.maxSeen.Load(), sink.calls())
	}
}
