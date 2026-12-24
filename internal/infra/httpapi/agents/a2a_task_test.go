package agentshttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// Regression for CD-A2A-HANDOFF-SPECIALIST-STUCK: task.submit used to return
// a generic 500 both for an unknown agent_id and for a not-yet-active one.
// a2aTaskErr now maps both to real sentinels (404 / 422) — these tests pin
// that at the HTTP layer, not just the app-layer sentinel wrapping.

type fakeTaskRepo255 struct {
	store map[domain.TaskID]domain.AgentTask
}

func (r *fakeTaskRepo255) Save(_ context.Context, t domain.AgentTask) error {
	if r.store == nil {
		r.store = make(map[domain.TaskID]domain.AgentTask)
	}
	r.store[t.ID] = t
	return nil
}
func (r *fakeTaskRepo255) FindByID(_ context.Context, id domain.TaskID) (domain.AgentTask, error) {
	t, ok := r.store[id]
	if !ok {
		return domain.AgentTask{}, domain.ErrTaskNotFound
	}
	return t, nil
}
func (r *fakeTaskRepo255) ListByAgent(_ context.Context, _ domain.AgentProfileID, _ *domain.TaskStatus) ([]domain.AgentTask, error) {
	return nil, nil
}
func (r *fakeTaskRepo255) Delete(_ context.Context, id domain.TaskID) error {
	delete(r.store, id)
	return nil
}

func newA2ATaskSrv(t *testing.T) (*httptest.Server, *fakeProfileRepo255) {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	tasks := appregistry.NewTaskService(&fakeTaskRepo255{}, profiles, clk)
	scheduler := appregistry.NewAgentSchedulerService(instances, handoffs, appregistry.NopAgentSessionPort{}, appregistry.NopAgentProcessSupervisor{}, appregistry.NopAgentDeliveryPort{}, clk)
	h := agentshttp.NewAgentA2AHandlers(tasks, scheduler, appregistry.NopAgentDeliveryPort{})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), profiles
}

func TestTaskSubmit_UnknownAgent_404(t *testing.T) {
	srv, _ := newA2ATaskSrv(t)
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/a2a.task.send", map[string]any{"agent_id": "no-such-agent", "prompt": "hi"})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want 404, got %d", resp.StatusCode)
	}
}

func TestTaskSubmit_DraftAgent_422(t *testing.T) {
	srv, profiles := newA2ATaskSrv(t)
	defer srv.Close()
	profiles.store["draft-agent"] = domain.AgentProfile{ID: "draft-agent", Role: domain.RoleSpecialist, Status: domain.StatusDraft}

	resp := postJSON(t, srv, "/tools/a2a.task.send", map[string]any{"agent_id": "draft-agent", "prompt": "hi"})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", resp.StatusCode)
	}
}

func TestTaskSubmit_ActiveAgent_201(t *testing.T) {
	srv, profiles := newA2ATaskSrv(t)
	defer srv.Close()
	profiles.store["active-agent"] = domain.AgentProfile{ID: "active-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive}

	resp := postJSON(t, srv, "/tools/a2a.task.send", map[string]any{"agent_id": "active-agent", "prompt": "hi"})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("want 201, got %d", resp.StatusCode)
	}
}
