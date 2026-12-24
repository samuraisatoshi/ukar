package agentregistry_test

import (
	"context"
	"errors"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// Regression for CD-A2A-HANDOFF-SPECIALIST-STUCK: TaskService.Submit returned
// a bare fmt.Errorf for a not-active agent, which a2aTaskErr mapped to a
// generic 500 (no sentinel to match on). These tests pin that Submit now
// wraps domain.ErrAgentNotActive so the HTTP layer can map it to 422, and
// that ErrProfileNotFound survives unwrapped for a 404 mapping.

type fakeTaskRepo struct {
	store map[domain.TaskID]domain.AgentTask
}

func newFakeTaskRepo() *fakeTaskRepo {
	return &fakeTaskRepo{store: make(map[domain.TaskID]domain.AgentTask)}
}

func (r *fakeTaskRepo) Save(_ context.Context, t domain.AgentTask) error {
	r.store[t.ID] = t
	return nil
}
func (r *fakeTaskRepo) FindByID(_ context.Context, id domain.TaskID) (domain.AgentTask, error) {
	t, ok := r.store[id]
	if !ok {
		return domain.AgentTask{}, domain.ErrTaskNotFound
	}
	return t, nil
}
func (r *fakeTaskRepo) ListByAgent(_ context.Context, _ domain.AgentProfileID, _ *domain.TaskStatus) ([]domain.AgentTask, error) {
	return nil, nil
}
func (r *fakeTaskRepo) Delete(_ context.Context, id domain.TaskID) error {
	delete(r.store, id)
	return nil
}

func TestTaskServiceSubmit_AgentNotActive_WrapsSentinel(t *testing.T) {
	profiles := newFakeProfileRepo()
	profiles.store["draft-agent"] = domain.AgentProfile{
		ID: "draft-agent", Role: domain.RoleSpecialist, Status: domain.StatusDraft,
	}
	svc := appregistry.NewTaskService(newFakeTaskRepo(), profiles, testClock)

	_, err := svc.Submit(context.Background(), "draft-agent", "do something")
	if !errors.Is(err, domain.ErrAgentNotActive) {
		t.Errorf("expected ErrAgentNotActive, got: %v", err)
	}
}

func TestTaskServiceSubmit_UnknownAgent_WrapsProfileNotFound(t *testing.T) {
	profiles := newFakeProfileRepo()
	svc := appregistry.NewTaskService(newFakeTaskRepo(), profiles, testClock)

	_, err := svc.Submit(context.Background(), "nope", "do something")
	if !errors.Is(err, domain.ErrProfileNotFound) {
		t.Errorf("expected ErrProfileNotFound, got: %v", err)
	}
}

func TestTaskServiceSubmit_ActiveAgent_Succeeds(t *testing.T) {
	profiles := newFakeProfileRepo()
	profiles.store["active-agent"] = domain.AgentProfile{
		ID: "active-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}
	svc := appregistry.NewTaskService(newFakeTaskRepo(), profiles, testClock)

	task, err := svc.Submit(context.Background(), "active-agent", "do something")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if task.AgentID != "active-agent" {
		t.Errorf("expected task for active-agent, got %q", task.AgentID)
	}
}
