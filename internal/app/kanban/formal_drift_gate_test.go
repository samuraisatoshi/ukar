package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeFormalDriftChecker struct {
	issues  []string
	err     error
	hasSpec bool
	hasErr  error
}

func (f *fakeFormalDriftChecker) CheckCardFormalDrift(context.Context, string, string) ([]string, error) {
	return f.issues, f.err
}

func (f *fakeFormalDriftChecker) HasCardVerificationSpec(context.Context, string, string) (bool, error) {
	return f.hasSpec, f.hasErr
}

func TestFormalDriftGate_BlocksStaleAndAllowsWaiver(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.FormalDrift = &fakeFormalDriftChecker{issues: []string{"spec vs-1: changed internal/a.go"}, hasSpec: true}

	c := testCard("CD-DRIFT-1")
	c.Agent = "author-bot"
	c.Status = kanban.StatusReview
	err := svc.checkFormalDriftGate(context.Background(), c)
	if !errors.Is(err, kanban.ErrInvalidTransition) || !strings.Contains(err.Error(), "changed internal/a.go") {
		t.Fatalf("expected formal drift block, got %v", err)
	}

	c.Metadata = map[string]string{"formal_drift_waived": "docs-only follow-up"}
	if err := svc.checkFormalDriftGate(context.Background(), c); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("expected bare waiver without actor to remain blocked, got %v", err)
	}

	c.Metadata = map[string]string{"formal_drift_waived": "author-bot: self waiver"}
	if err := svc.checkFormalDriftGate(context.Background(), c); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("expected author self-waiver to remain blocked, got %v", err)
	}

	c.Metadata = map[string]string{"formal_drift_waived": "judge-bot: docs-only follow-up"}
	if err := svc.checkFormalDriftGate(context.Background(), c); err != nil {
		t.Fatalf("expected independent waiver to allow transition, got %v", err)
	}

	// Fail-closed on infrastructure error.
	svc.ports.FormalDrift = &fakeFormalDriftChecker{err: errors.New("offline")}
	c.Metadata = nil
	if err := svc.checkFormalDriftGate(context.Background(), c); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("expected fail-closed on infra error, got %v", err)
	}
}

func TestFormalDriftGate_RequiresSpecWhenTLARequired(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.FormalDrift = &fakeFormalDriftChecker{hasSpec: false}

	// Normal card with 0 specs passes.
	normal := testCard("CD-NORMAL-1")
	normal.Status = kanban.StatusReview
	if err := svc.checkFormalDriftGate(context.Background(), normal); err != nil {
		t.Fatalf("expected normal card with 0 specs to pass, got %v", err)
	}

	// Card with tla_required=true and 0 specs is blocked unless validly waived.
	req := testCard("CD-TLA-1")
	req.Agent = "author-bot"
	req.Status = kanban.StatusReview
	req.Metadata = map[string]string{"tla_required": "true"}
	if err := svc.checkFormalDriftGate(context.Background(), req); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("expected tla_required card with 0 specs to be blocked, got %v", err)
	}

	req.Metadata["formal_drift_waived"] = "human-reviewer: spike only"
	if err := svc.checkFormalDriftGate(context.Background(), req); err != nil {
		t.Fatalf("expected independent waiver to unblock tla_required card, got %v", err)
	}
}
