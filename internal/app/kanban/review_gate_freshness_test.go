package kbapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeReviewFreshness struct {
	missing []string
	err     error
}

func (f *fakeReviewFreshness) CheckFreshness(_ context.Context, _ string, _ time.Time) ([]string, error) {
	return f.missing, f.err
}

func cardWithStartedAt(id string, startedAt time.Time) kanban.Card {
	c := testCard(id)
	c.StartedAt = startedAt
	return c
}

func TestReviewFreshness_NilPort_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("nil port should not block: %v", err)
	}
}

func TestReviewFreshness_ZeroStartedAt_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"domainmap-analyze"}}
	if err := svc.checkReviewFreshnessGate(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("zero StartedAt should not block: %v", err)
	}
}

func TestReviewFreshness_AllFresh_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: nil}
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("all fresh should not block: %v", err)
	}
}

func TestReviewFreshness_StaleArtifacts_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"domainmap-analyze", "rag-index"}}
	c := cardWithStartedAt("CD-1", time.Now())
	err := svc.checkReviewFreshnessGate(context.Background(), c)
	if !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Errorf("stale artifacts: got %v, want ErrReviewGateStale", err)
	}
}

func TestReviewFreshness_AdapterError_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{err: errors.New("jobs offline")}
	c := cardWithStartedAt("CD-1", time.Now())
	if err := svc.checkReviewFreshnessGate(context.Background(), c); err != nil {
		t.Errorf("adapter error should not block: %v", err)
	}
}

func TestReviewFreshness_OneStale_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ReviewFreshness = &fakeReviewFreshness{missing: []string{"rag-index"}}
	c := cardWithStartedAt("CD-1", time.Now())
	err := svc.checkReviewFreshnessGate(context.Background(), c)
	if !errors.Is(err, kanban.ErrReviewGateStale) {
		t.Errorf("one stale artifact: got %v, want ErrReviewGateStale", err)
	}
}
