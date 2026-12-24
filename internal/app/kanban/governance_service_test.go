package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func newGovSvc() (*GovernanceService, *fakeCardRepo, *fakeGateRepo) {
	cr := newFakeCardRepo()
	gr := newFakeGateRepo()
	return NewGovernanceService(cr, gr, newClock(), nil, nil, nil), cr, gr
}

func TestGovernanceNextStepPerStatus(t *testing.T) {
	svc, cr, _ := newGovSvc()
	ctx := context.Background()

	cases := []struct {
		status kanban.CardStatus
		want   kanban.CardStatus
	}{
		{kanban.StatusBacklog, kanban.StatusGrooming},
		{kanban.StatusDoing, kanban.StatusReview},
		{kanban.StatusReview, kanban.StatusTested},
		{kanban.StatusBlocked, kanban.StatusDoing},
	}
	for _, tc := range cases {
		c, _ := kanban.NewCard("CD-"+string(tc.status), "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
		c.Status = tc.status
		_ = cr.SaveCard(ctx, c)
		act, err := svc.NextStep(ctx, c.ID)
		if err != nil {
			t.Fatalf("next step %s: %v", tc.status, err)
		}
		if act.ToStatus != tc.want {
			t.Errorf("status %s: want next %s, got %s", tc.status, tc.want, act.ToStatus)
		}
	}
}

func TestGovernanceGateFailBlocksPhase(t *testing.T) {
	svc, cr, _ := newGovSvc()
	ctx := context.Background()
	seedCard(t, cr, "CD-1")

	if err := svc.RunGate(ctx, "CD-1", "review", "build"); err != nil {
		t.Fatalf("run gate: %v", err)
	}
	// Pending gate blocks.
	if ok, _ := svc.PhaseGatesMet(ctx, "CD-1", "review"); ok {
		t.Error("pending gate must block phase")
	}
	// Failed gate blocks and records evidence.
	if err := svc.FailGate(ctx, "CD-1", "review", "build", "compile error in foo.go"); err != nil {
		t.Fatalf("fail gate: %v", err)
	}
	if ok, _ := svc.PhaseGatesMet(ctx, "CD-1", "review"); ok {
		t.Error("failed gate must block phase")
	}
	gates, _ := svc.gates.ListGatesByPhase(ctx, "CD-1", "review")
	if len(gates) != 1 || gates[0].Status != kanban.GateFailed || gates[0].Evidence == "" {
		t.Errorf("failed gate not recorded with evidence: %+v", gates)
	}
	// Passing the gate unblocks.
	if err := svc.PassGate(ctx, "CD-1", "review", "build", "go build + vet pass"); err != nil {
		t.Fatalf("pass gate: %v", err)
	}
	if ok, _ := svc.PhaseGatesMet(ctx, "CD-1", "review"); !ok {
		t.Error("passed gate must unblock phase")
	}

	// A skipped gate also unblocks.
	_ = svc.RunGate(ctx, "CD-1", "review", "optional")
	_ = svc.SkipGate(ctx, "CD-1", "review", "optional", "not applicable")
	if ok, _ := svc.PhaseGatesMet(ctx, "CD-1", "review"); !ok {
		t.Error("passed+skipped gates must leave phase met")
	}
}

// TestGovernanceGate_UnknownCard covers CD-GATEPASS-500: resolving a gate
// (run/pass/fail/skip) for a card that doesn't exist must return
// kanban.ErrNotFound (mapped to HTTP 404), not a raw Postgres foreign-key
// error falling through to a generic 500.
func TestGovernanceGate_UnknownCard(t *testing.T) {
	svc, _, _ := newGovSvc()
	ctx := context.Background()

	calls := []struct {
		name string
		fn   func() error
	}{
		{"run", func() error { return svc.RunGate(ctx, "CD-GHOST", "review", "build") }},
		{"pass", func() error { return svc.PassGate(ctx, "CD-GHOST", "review", "build", "evidence") }},
		{"fail", func() error { return svc.FailGate(ctx, "CD-GHOST", "review", "build", "evidence") }},
		{"skip", func() error { return svc.SkipGate(ctx, "CD-GHOST", "review", "build", "evidence") }},
	}
	for _, c := range calls {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if err := c.fn(); !errors.Is(err, kanban.ErrNotFound) {
				t.Errorf("%s on unknown card: want ErrNotFound, got %v", c.name, err)
			}
		})
	}
}

func TestGovernanceGate_EmptyEvidence(t *testing.T) {
	svc, cr, _ := newGovSvc()
	ctx := context.Background()
	seedCard(t, cr, "CD-1")

	type call struct {
		name string
		fn   func(evidence string) error
	}
	calls := []call{
		{"pass", func(ev string) error { return svc.PassGate(ctx, "CD-1", "review", "build", ev) }},
		{"fail", func(ev string) error { return svc.FailGate(ctx, "CD-1", "review", "build", ev) }},
		{"skip", func(ev string) error { return svc.SkipGate(ctx, "CD-1", "review", "build", ev) }},
	}

	for _, c := range calls {
		c := c
		t.Run(c.name+"_empty", func(t *testing.T) {
			if err := c.fn(""); !errors.Is(err, kanban.ErrEmptyEvidence) {
				t.Errorf("%s empty: want ErrEmptyEvidence, got %v", c.name, err)
			}
		})
		t.Run(c.name+"_whitespace", func(t *testing.T) {
			if err := c.fn("   "); !errors.Is(err, kanban.ErrEmptyEvidence) {
				t.Errorf("%s whitespace: want ErrEmptyEvidence, got %v", c.name, err)
			}
		})
		t.Run(c.name+"_valid", func(t *testing.T) {
			if err := c.fn("legitimate evidence"); err != nil {
				t.Errorf("%s valid: unexpected error: %v", c.name, err)
			}
		})
	}
}
