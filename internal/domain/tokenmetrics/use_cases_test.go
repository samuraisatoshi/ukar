package tokenmetrics

import (
	"context"
	"testing"
)

// fakeRepo implements TokenMetricsRepository for use-case unit tests. Only the
// methods exercised here return meaningful data; the rest are inert.
type fakeRepo struct {
	byIDs      []CardReport
	byIDsCalls int
	lastIDs    []string
}

func (f *fakeRepo) Save(_ context.Context, r TokenRecord) (TokenRecord, error) { return r, nil }
func (f *fakeRepo) History(_ context.Context, _ RecordFilter) ([]TokenRecord, error) {
	return nil, nil
}
func (f *fakeRepo) AgentReport(_ context.Context, _ string) ([]AgentReport, error) { return nil, nil }
func (f *fakeRepo) CardReport(_ context.Context, _ string) ([]CardReport, error)   { return nil, nil }
func (f *fakeRepo) CardReportByIDs(_ context.Context, ids []string) ([]CardReport, error) {
	f.byIDsCalls++
	f.lastIDs = ids
	return f.byIDs, nil
}
func (f *fakeRepo) SprintReport(_ context.Context, _ string) ([]SprintReport, error) { return nil, nil }
func (f *fakeRepo) Summary(_ context.Context) (Summary, error)                       { return Summary{}, nil }

// TestEpicReport_AggregatesCardCosts: epic totals are the sum of its cards (CD-735).
func TestEpicReport_AggregatesCardCosts(t *testing.T) {
	repo := &fakeRepo{byIDs: []CardReport{
		{CardID: "CD-1", TotalInput: 1000, TotalOutput: 2000, RecordCount: 3, CostUSD: 1.5},
		{CardID: "CD-2", TotalInput: 500, TotalOutput: 100, RecordCount: 2, CostUSD: 0.5},
	}}
	uc := NewUseCases(repo)
	rep, err := uc.EpicReport(context.Background(), EpicReportCmd{EpicID: "EP-1", CardIDs: []string{"CD-1", "CD-2"}})
	if err != nil {
		t.Fatalf("EpicReport: %v", err)
	}
	if rep.EpicID != "EP-1" || rep.CardCount != 2 {
		t.Fatalf("epicId=%q cardCount=%d, want EP-1/2", rep.EpicID, rep.CardCount)
	}
	if rep.TotalInput != 1500 || rep.TotalOutput != 2100 || rep.RecordCount != 5 {
		t.Fatalf("totals in=%d out=%d count=%d, want 1500/2100/5", rep.TotalInput, rep.TotalOutput, rep.RecordCount)
	}
	if rep.CostUSD != 2.0 {
		t.Fatalf("costUsd=%v, want 2.0", rep.CostUSD)
	}
	if len(rep.Cards) != 2 {
		t.Fatalf("cards breakdown len=%d, want 2", len(rep.Cards))
	}
}

// TestEpicReport_EmptyCards: an epic with no cards yields a zero report and never
// hits the repository.
func TestEpicReport_EmptyCards(t *testing.T) {
	repo := &fakeRepo{}
	uc := NewUseCases(repo)
	rep, err := uc.EpicReport(context.Background(), EpicReportCmd{EpicID: "EP-EMPTY"})
	if err != nil {
		t.Fatalf("EpicReport: %v", err)
	}
	if repo.byIDsCalls != 0 {
		t.Fatalf("repo called %d times for empty epic, want 0", repo.byIDsCalls)
	}
	if rep.CardCount != 0 || rep.CostUSD != 0 || rep.TotalTokens() != 0 {
		t.Fatalf("non-zero report for empty epic: %+v", rep)
	}
	if rep.Cards == nil {
		t.Fatalf("Cards should be non-nil empty slice")
	}
}

// TestEpicReport_RecomputesMissingCost: legacy rows with cost 0 but tokens > 0 are
// repriced with the default model cost so the epic total is never silently 0.
func TestEpicReport_RecomputesMissingCost(t *testing.T) {
	repo := &fakeRepo{byIDs: []CardReport{
		{CardID: "CD-9", TotalInput: 1_000_000, TotalOutput: 0, RecordCount: 1, CostUSD: 0},
	}}
	uc := NewUseCases(repo)
	rep, err := uc.EpicReport(context.Background(), EpicReportCmd{EpicID: "EP-9", CardIDs: []string{"CD-9"}})
	if err != nil {
		t.Fatalf("EpicReport: %v", err)
	}
	// default cost = 3.00/Mtok input → 1M in = 3.0
	if rep.CostUSD != 3.0 {
		t.Fatalf("costUsd=%v, want 3.0 (recomputed default)", rep.CostUSD)
	}
}
