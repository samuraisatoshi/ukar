package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeFormalDriftChecker struct {
	issues []string
	err    error
}

func (f *fakeFormalDriftChecker) CheckCardFormalDrift(context.Context, string, string) ([]string, error) {
	return f.issues, f.err
}

func TestFormalDriftGate_BlocksStaleAndAllowsWaiver(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.FormalDrift = &fakeFormalDriftChecker{issues: []string{"spec vs-1: changed internal/a.go"}}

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

	svc.ports.FormalDrift = &fakeFormalDriftChecker{err: errors.New("offline")}
	c.Metadata = nil
	if err := svc.checkFormalDriftGate(context.Background(), c); err != nil {
		t.Fatalf("expected fail-open on infra error, got %v", err)
	}
}
