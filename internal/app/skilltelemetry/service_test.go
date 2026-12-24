package skilltelemetryapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// fixedClock is a deterministic skilltelemetry.Clock for tests.
type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func newFixedClock() fixedClock { return fixedClock{t: time.Unix(1700000000, 0).UTC()} }

// fakeStore is an in-memory skilltelemetry.Store double, filtering exactly
// the way the Postgres implementation is documented to: an empty
// CardTaskID/CardID query key never matches any row, even one whose own
// CardTaskID/CardID happens to be empty.
type fakeStore struct {
	invocations map[string]skilltelemetry.Invocation
}

func newFakeStore() *fakeStore {
	return &fakeStore{invocations: map[string]skilltelemetry.Invocation{}}
}

func (s *fakeStore) Save(_ context.Context, inv skilltelemetry.Invocation) error {
	s.invocations[inv.ID] = inv
	return nil
}

func (s *fakeStore) Get(_ context.Context, id string) (skilltelemetry.Invocation, error) {
	inv, ok := s.invocations[id]
	if !ok {
		return skilltelemetry.Invocation{}, skilltelemetry.ErrNotFound
	}
	return inv, nil
}

func (s *fakeStore) UpdateOutcome(_ context.Context, id string, outcome skilltelemetry.Outcome, resolvedAt time.Time) error {
	inv, ok := s.invocations[id]
	if !ok {
		return skilltelemetry.ErrNotFound
	}
	inv.Outcome = outcome
	ra := resolvedAt
	inv.ResolvedAt = &ra
	s.invocations[id] = inv
	return nil
}

func (s *fakeStore) FindUnresolvedByCardTask(_ context.Context, cardTaskID string) ([]skilltelemetry.Invocation, error) {
	if cardTaskID == "" {
		return nil, nil
	}
	var out []skilltelemetry.Invocation
	for _, inv := range s.invocations {
		if inv.CardTaskID == cardTaskID && inv.Outcome == skilltelemetry.OutcomeUnknown {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (s *fakeStore) FindUnresolvedByCard(_ context.Context, cardID string) ([]skilltelemetry.Invocation, error) {
	if cardID == "" {
		return nil, nil
	}
	var out []skilltelemetry.Invocation
	for _, inv := range s.invocations {
		if inv.CardID == cardID && inv.Outcome == skilltelemetry.OutcomeUnknown {
			out = append(out, inv)
		}
	}
	return out, nil
}

// EfficacyReport mirrors the Postgres adapter's aggregation semantics
// (github.com/samuraisatoshi/ukar/internal/infra/postgres.PgSkillTelemetryStore.EfficacyReport) in
// memory: group by SkillName within [since, until), success_rate excludes
// still-unknown invocations from its denominator.
func (s *fakeStore) EfficacyReport(_ context.Context, workspaceID string, since, until time.Time) ([]skilltelemetry.SkillEfficacy, error) {
	byName := map[string]*skilltelemetry.SkillEfficacy{}
	var order []string
	for _, inv := range s.invocations {
		if inv.WorkspaceID != workspaceID {
			continue
		}
		if inv.InvokedAt.Before(since) || !inv.InvokedAt.Before(until) {
			continue
		}
		e, ok := byName[inv.SkillName]
		if !ok {
			e = &skilltelemetry.SkillEfficacy{SkillName: inv.SkillName}
			byName[inv.SkillName] = e
			order = append(order, inv.SkillName)
		}
		e.Total++
		switch inv.Outcome {
		case skilltelemetry.OutcomeSuccess:
			e.Success++
		case skilltelemetry.OutcomeFailure:
			e.Failure++
		}
	}
	var out []skilltelemetry.SkillEfficacy
	for _, name := range order {
		e := byName[name]
		if resolved := e.Success + e.Failure; resolved > 0 {
			e.SuccessRate = float64(e.Success) / float64(resolved)
		}
		out = append(out, *e)
	}
	return out, nil
}

func TestRecordInvocation_CreatesWithOutcomeUnknown(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())

	inv, err := svc.RecordInvocation(context.Background(), "ws-1", "start-card-ukar", "CD-1", "CD-1-T01")
	if err != nil {
		t.Fatalf("record invocation: %v", err)
	}
	if inv.Outcome != skilltelemetry.OutcomeUnknown {
		t.Errorf("want OutcomeUnknown, got %v", inv.Outcome)
	}
	if inv.ID == "" {
		t.Error("want non-empty invocation id")
	}
	stored, err := store.Get(context.Background(), inv.ID)
	if err != nil {
		t.Fatalf("get stored invocation: %v", err)
	}
	if stored.SkillName != "start-card-ukar" || stored.CardID != "CD-1" || stored.CardTaskID != "CD-1-T01" {
		t.Errorf("stored invocation mismatch: %+v", stored)
	}
}

func TestResolveByCardTask_ResolvesAllUnknownInvocationsToFailure(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())
	ctx := context.Background()

	// Two invocations of the same skill against the same cardtask (a skill
	// invoked more than once while working it) — both must resolve.
	inv1, _ := svc.RecordInvocation(ctx, "ws-1", "skill-a", "CD-1", "CD-1-T01")
	inv2, _ := svc.RecordInvocation(ctx, "ws-1", "skill-a", "CD-1", "CD-1-T01")
	// A third invocation against a different cardtask must NOT be touched.
	other, _ := svc.RecordInvocation(ctx, "ws-1", "skill-a", "CD-1", "CD-1-T02")

	if err := svc.ResolveByCardTask(ctx, "CD-1-T01", skilltelemetry.OutcomeFailure); err != nil {
		t.Fatalf("resolve by cardtask: %v", err)
	}

	for _, id := range []string{inv1.ID, inv2.ID} {
		got, _ := store.Get(ctx, id)
		if got.Outcome != skilltelemetry.OutcomeFailure {
			t.Errorf("invocation %s: want OutcomeFailure, got %v", id, got.Outcome)
		}
		if got.ResolvedAt == nil {
			t.Errorf("invocation %s: want ResolvedAt set", id)
		}
	}
	gotOther, _ := store.Get(ctx, other.ID)
	if gotOther.Outcome != skilltelemetry.OutcomeUnknown {
		t.Errorf("unrelated cardtask invocation must stay unknown, got %v", gotOther.Outcome)
	}
}

func TestResolveByCard_ResolvesUnknownInvocationsToSuccess(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())
	ctx := context.Background()

	inv, _ := svc.RecordInvocation(ctx, "ws-1", "skill-b", "CD-9", "")

	if err := svc.ResolveByCard(ctx, "CD-9", skilltelemetry.OutcomeSuccess); err != nil {
		t.Fatalf("resolve by card: %v", err)
	}
	got, _ := store.Get(ctx, inv.ID)
	if got.Outcome != skilltelemetry.OutcomeSuccess {
		t.Errorf("want OutcomeSuccess, got %v", got.Outcome)
	}
}

// TestInvocation_WithoutCardOrCardTask_NeverResolves covers the acceptance
// criterion: an invocation with no card/cardtask association legitimately
// stays Outcome=unknown forever — that is not an error, neither
// ResolveByCardTask nor ResolveByCard touches it, and calling them with the
// empty id (as the hooks would, given no association) is itself a no-op.
func TestInvocation_WithoutCardOrCardTask_NeverResolves(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())
	ctx := context.Background()

	inv, err := svc.RecordInvocation(ctx, "ws-1", "ad-hoc-skill", "", "")
	if err != nil {
		t.Fatalf("record invocation: %v", err)
	}

	// Hooks must never call the resolvers with an empty id, but even if they
	// did, it must be a no-op rather than an error or a spurious resolve.
	if err := svc.ResolveByCardTask(ctx, "", skilltelemetry.OutcomeFailure); err != nil {
		t.Fatalf("resolve by cardtask(\"\"): %v", err)
	}
	if err := svc.ResolveByCard(ctx, "", skilltelemetry.OutcomeSuccess); err != nil {
		t.Fatalf("resolve by card(\"\"): %v", err)
	}

	got, _ := store.Get(ctx, inv.ID)
	if got.Outcome != skilltelemetry.OutcomeUnknown {
		t.Errorf("invocation without card/cardtask must stay unknown, got %v", got.Outcome)
	}
	if got.ResolvedAt != nil {
		t.Error("want ResolvedAt nil")
	}
}

func TestResolveOutcome_Direct(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())
	ctx := context.Background()

	inv, _ := svc.RecordInvocation(ctx, "ws-1", "skill-c", "", "")
	if err := svc.ResolveOutcome(ctx, inv.ID, skilltelemetry.OutcomeSuccess); err != nil {
		t.Fatalf("resolve outcome: %v", err)
	}
	got, _ := store.Get(ctx, inv.ID)
	if got.Outcome != skilltelemetry.OutcomeSuccess {
		t.Errorf("want OutcomeSuccess, got %v", got.Outcome)
	}
}

func TestResolveOutcome_UnknownInvocation_Errors(t *testing.T) {
	svc := NewTelemetryService(newFakeStore(), newFixedClock())
	if err := svc.ResolveOutcome(context.Background(), "missing", skilltelemetry.OutcomeSuccess); err == nil {
		t.Error("want error resolving an unknown invocation id")
	}
}

// TestEfficacyReport_AggregatesBySkillWithinWindow covers the
// CD-SKILLTELEMETRY-MCP-REPORT AC: efficacy-report groups by SkillName,
// filters to the [since, until) window, and computes success_rate over
// resolved (success+failure) invocations only — a still-unknown invocation
// counts toward Total but never dilutes the rate.
func TestEfficacyReport_AggregatesBySkillWithinWindow(t *testing.T) {
	store := newFakeStore()
	svc := NewTelemetryService(store, newFixedClock())
	ctx := context.Background()
	base := time.Unix(1700000000, 0).UTC()

	mk := func(id, workspaceID, skill string, at time.Time, outcome skilltelemetry.Outcome) {
		store.invocations[id] = skilltelemetry.Invocation{
			ID: id, WorkspaceID: workspaceID, SkillName: skill, InvokedAt: at, Outcome: outcome,
		}
	}
	mk("in-1", "ws-1", "skill-a", base, skilltelemetry.OutcomeSuccess)
	mk("in-2", "ws-1", "skill-a", base.Add(time.Hour), skilltelemetry.OutcomeFailure)
	mk("in-3", "ws-1", "skill-a", base.Add(2*time.Hour), skilltelemetry.OutcomeUnknown)
	mk("in-4", "ws-1", "skill-b", base, skilltelemetry.OutcomeSuccess)
	// Outside [since, until) — must be excluded.
	mk("in-5", "ws-1", "skill-a", base.Add(-time.Hour), skilltelemetry.OutcomeSuccess)
	mk("in-6", "ws-1", "skill-a", base.Add(48*time.Hour), skilltelemetry.OutcomeSuccess)
	// Different workspace — must be excluded regardless of window.
	mk("in-7", "ws-2", "skill-a", base, skilltelemetry.OutcomeSuccess)

	since, until := base, base.Add(24*time.Hour)
	report, err := svc.EfficacyReport(ctx, "ws-1", since, until)
	if err != nil {
		t.Fatalf("efficacy report: %v", err)
	}
	byName := map[string]skilltelemetry.SkillEfficacy{}
	for _, e := range report {
		byName[e.SkillName] = e
	}

	a, ok := byName["skill-a"]
	if !ok {
		t.Fatal("want skill-a in report")
	}
	if a.Total != 3 || a.Success != 1 || a.Failure != 1 {
		t.Errorf("skill-a: got total=%d success=%d failure=%d, want 3/1/1", a.Total, a.Success, a.Failure)
	}
	if a.SuccessRate != 0.5 {
		t.Errorf("skill-a: want success_rate 0.5, got %v", a.SuccessRate)
	}

	b, ok := byName["skill-b"]
	if !ok {
		t.Fatal("want skill-b in report")
	}
	if b.Total != 1 || b.Success != 1 || b.SuccessRate != 1.0 {
		t.Errorf("skill-b: got %+v, want total=1 success=1 success_rate=1.0", b)
	}
}
