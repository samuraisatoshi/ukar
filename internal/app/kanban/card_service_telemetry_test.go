package kbapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// fakeCardTelemetryResolver records ResolveByCard calls for assertions.
type fakeCardTelemetryResolver struct {
	calls   int
	cardID  string
	outcome skilltelemetry.Outcome
}

func (f *fakeCardTelemetryResolver) ResolveByCard(_ context.Context, cardID string, outcome skilltelemetry.Outcome) error {
	f.calls++
	f.cardID = cardID
	f.outcome = outcome
	return nil
}

func TestMeetCriterion_ResolvesTelemetrySuccess(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	c := groomedReadyCard("CD-TEL-1")
	_ = cr.SaveCard(ctx, c)

	tr := &fakeCardTelemetryResolver{}
	svc.SetTelemetryResolver(tr)

	if err := svc.MeetCriterion(ctx, "CD-TEL-1", 0); err != nil {
		t.Fatalf("meet criterion: %v", err)
	}
	if !cr.cards["CD-TEL-1"].Criteria[0].Met {
		t.Error("criterion 0 must be marked met")
	}
	if tr.calls != 1 {
		t.Fatalf("want 1 ResolveByCard call, got %d", tr.calls)
	}
	if tr.cardID != "CD-TEL-1" {
		t.Errorf("want cardID CD-TEL-1, got %q", tr.cardID)
	}
	if tr.outcome != skilltelemetry.OutcomeSuccess {
		t.Errorf("want OutcomeSuccess, got %v", tr.outcome)
	}
}

// TestMeetCriterion_NilResolver_IsNoOp covers the nil-safe hook contract:
// CardService with no telemetry resolver wired behaves exactly as before.
func TestMeetCriterion_NilResolver_IsNoOp(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	c := groomedReadyCard("CD-TEL-2")
	_ = cr.SaveCard(ctx, c)

	// telemetryResolver intentionally left nil (default zero value).
	if err := svc.MeetCriterion(ctx, "CD-TEL-2", 0); err != nil {
		t.Fatalf("meet criterion with nil resolver must not error: %v", err)
	}
	if !cr.cards["CD-TEL-2"].Criteria[0].Met {
		t.Error("criterion 0 must still be marked met")
	}
}
