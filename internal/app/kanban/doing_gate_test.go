package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeCardTaskChecker struct {
	has bool
	err error
}

func (f *fakeCardTaskChecker) HasTasks(_ context.Context, _ string) (bool, error) {
	return f.has, f.err
}

func TestDoingGate_NilPort_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	if err := svc.checkCardTasksExist(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("nil port should not block: %v", err)
	}
}

func TestDoingGate_HasTasks_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.CardTaskChecker = &fakeCardTaskChecker{has: true}
	if err := svc.checkCardTasksExist(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("card with tasks should not block: %v", err)
	}
}

func TestDoingGate_NoTasks_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.CardTaskChecker = &fakeCardTaskChecker{has: false}
	err := svc.checkCardTasksExist(context.Background(), testCard("CD-1"))
	if !errors.Is(err, kanban.ErrNoCardTasks) {
		t.Errorf("no tasks: got %v, want ErrNoCardTasks", err)
	}
}

func TestDoingGate_AdapterError_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.CardTaskChecker = &fakeCardTaskChecker{err: errors.New("db offline")}
	if err := svc.checkCardTasksExist(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("adapter error should not block: %v", err)
	}
}
