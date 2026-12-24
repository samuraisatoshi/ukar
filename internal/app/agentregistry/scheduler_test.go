package agentregistry_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// ── fakes ─────────────────────────────────────────────────────────────────────

type fakeInstanceRepo struct {
	store       map[domain.InstanceID]domain.AgentInstance
	leastLoaded *domain.AgentInstance // if nil → ErrInstanceNotFound
}

func newFakeInstanceRepo() *fakeInstanceRepo {
	return &fakeInstanceRepo{store: make(map[domain.InstanceID]domain.AgentInstance)}
}

func (r *fakeInstanceRepo) Save(_ context.Context, i domain.AgentInstance) error {
	r.store[i.ID] = i
	return nil
}
func (r *fakeInstanceRepo) FindByID(_ context.Context, id domain.InstanceID) (domain.AgentInstance, error) {
	i, ok := r.store[id]
	if !ok {
		return domain.AgentInstance{}, domain.ErrInstanceNotFound
	}
	return i, nil
}
func (r *fakeInstanceRepo) FindByProfileID(_ context.Context, _ domain.AgentProfileID) ([]domain.AgentInstance, error) {
	return nil, nil
}
func (r *fakeInstanceRepo) FindLeastLoaded(_ context.Context, _ string) (domain.AgentInstance, error) {
	if r.leastLoaded != nil {
		return *r.leastLoaded, nil
	}
	return domain.AgentInstance{}, domain.ErrInstanceNotFound
}
func (r *fakeInstanceRepo) FindHealthy(_ context.Context) ([]domain.AgentInstance, error) {
	var out []domain.AgentInstance
	for _, i := range r.store {
		if i.Status == domain.InstanceStatusHealthy {
			out = append(out, i)
		}
	}
	return out, nil
}
func (r *fakeInstanceRepo) Delete(_ context.Context, id domain.InstanceID) error {
	delete(r.store, id)
	return nil
}

type fakeHandoffRepo struct {
	store map[domain.HandoffID]domain.HandoffRequest
}

func newFakeHandoffRepo() *fakeHandoffRepo {
	return &fakeHandoffRepo{store: make(map[domain.HandoffID]domain.HandoffRequest)}
}

func (r *fakeHandoffRepo) Save(_ context.Context, h domain.HandoffRequest) error {
	r.store[h.ID] = h
	return nil
}
func (r *fakeHandoffRepo) FindByID(_ context.Context, id domain.HandoffID) (domain.HandoffRequest, error) {
	h, ok := r.store[id]
	if !ok {
		return domain.HandoffRequest{}, domain.ErrHandoffNotFound
	}
	return h, nil
}
func (r *fakeHandoffRepo) FindPendingTimedOut(_ context.Context, now time.Time) ([]domain.HandoffRequest, error) {
	var out []domain.HandoffRequest
	for _, h := range r.store {
		if (h.Status == domain.HandoffStatusPending || h.Status == domain.HandoffStatusAcknowledged) && h.AckDeadline.Before(now) {
			out = append(out, h)
		}
	}
	return out, nil
}
func (r *fakeHandoffRepo) MarkTimedOut(_ context.Context, id domain.HandoffID) (bool, error) {
	h, ok := r.store[id]
	if !ok || (h.Status != domain.HandoffStatusPending && h.Status != domain.HandoffStatusAcknowledged) {
		return false, nil
	}
	h.Status = domain.HandoffStatusTimeout
	r.store[id] = h
	return true, nil
}
func (r *fakeHandoffRepo) FindByWorkItem(_ context.Context, workItemID string) ([]domain.HandoffRequest, error) {
	var out []domain.HandoffRequest
	for _, h := range r.store {
		if h.WorkItemID == workItemID {
			out = append(out, h)
		}
	}
	return out, nil
}
func (r *fakeHandoffRepo) FindByTargetInstance(_ context.Context, id domain.InstanceID) ([]domain.HandoffRequest, error) {
	var out []domain.HandoffRequest
	for _, h := range r.store {
		if h.TargetInstanceID == id {
			out = append(out, h)
		}
	}
	return out, nil
}

type fakeSession struct {
	nextID domain.InstanceID
	err    error
}

func (s *fakeSession) CreateSession(_ context.Context, _ domain.AgentProfileID, _ string) (domain.InstanceID, error) {
	return s.nextID, s.err
}

type fakeSupervisor struct{ alive bool }

func (s *fakeSupervisor) Spawn(_ context.Context, profile domain.AgentProfile) (domain.InstanceID, error) {
	return domain.InstanceID("00000000-0000-4000-8000-000000000000"), nil
}
func (s *fakeSupervisor) Terminate(_ context.Context, _ domain.InstanceID) error { return nil }
func (s *fakeSupervisor) IsAlive(_ context.Context, _ domain.InstanceID) (bool, error) {
	return s.alive, nil
}
func (s *fakeSupervisor) ListManaged(_ context.Context) ([]appregistry.ManagedInstance, error) {
	return nil, nil
}

func newScheduler(instances *fakeInstanceRepo, handoffs *fakeHandoffRepo, session *fakeSession) *appregistry.AgentSchedulerService {
	return appregistry.NewAgentSchedulerService(instances, handoffs, session, &fakeSupervisor{}, appregistry.NopAgentDeliveryPort{}, testClock)
}


// ── tests ─────────────────────────────────────────────────────────────────────

func TestSpawnForCapability_ExistingInstance(t *testing.T) {
	instances := newFakeInstanceRepo()
	existing := domain.AgentInstance{
		ID:     "550e8400-e29b-41d4-a716-446655440100",
		Status: domain.InstanceStatusHealthy,
	}
	instances.leastLoaded = &existing

	svc := newScheduler(instances, newFakeHandoffRepo(), &fakeSession{nextID: "should-not-be-called"})
	got, err := svc.SpawnForCapability(context.Background(), "code-review")
	if err != nil {
		t.Fatalf("SpawnForCapability: %v", err)
	}
	if got.ID != existing.ID {
		t.Errorf("want existing instance %s, got %s", existing.ID, got.ID)
	}
}

func TestSpawnForCapability_Idempotent(t *testing.T) {
	instances := newFakeInstanceRepo()
	sessionID := domain.InstanceID("550e8400-e29b-41d4-a716-446655440101")
	session := &fakeSession{nextID: sessionID}
	svc := newScheduler(instances, newFakeHandoffRepo(), session)
	ctx := context.Background()

	first, err := svc.SpawnForCapability(ctx, "code-review")
	if err != nil {
		t.Fatalf("first spawn: %v", err)
	}

	// Second call: leastLoaded now returns the saved instance.
	instances.leastLoaded = &first
	second, err := svc.SpawnForCapability(ctx, "code-review")
	if err != nil {
		t.Fatalf("second spawn: %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("idempotent: want same ID %s, got %s", first.ID, second.ID)
	}
}

func TestSendMessage_CircuitOpenAfter3Failures(t *testing.T) {
	instances := newFakeInstanceRepo()
	stoppedID := domain.InstanceID("550e8400-e29b-41d4-a716-446655440102")
	instances.store[stoppedID] = domain.AgentInstance{
		ID:     stoppedID,
		Status: domain.InstanceStatusStopped,
	}

	svc := newScheduler(instances, newFakeHandoffRepo(), &fakeSession{})
	ctx := context.Background()

	var last error
	for i := 0; i < 4; i++ {
		last = svc.SendMessage(ctx, stoppedID, "ping")
	}
	if !errors.Is(last, appregistry.ErrCircuitOpen) {
		t.Errorf("want ErrCircuitOpen, got %v", last)
	}
}

func TestCreateHandoff_Idempotent(t *testing.T) {
	handoffs := newFakeHandoffRepo()
	svc := newScheduler(newFakeInstanceRepo(), handoffs, &fakeSession{})
	ctx := context.Background()

	req := domain.HandoffRequest{
		ID:               "550e8400-e29b-41d4-a716-446655440200",
		WorkItemID:       "CD-001",
		TargetInstanceID: "550e8400-e29b-41d4-a716-446655440100",
		Instructions:     "implement feature",
		AckDeadline:      testClock.Now().Add(5 * time.Minute),
	}

	h1, err := svc.CreateHandoff(ctx, req)
	if err != nil {
		t.Fatalf("first CreateHandoff: %v", err)
	}

	// Second call with same work_item + target must return the existing one.
	h2, err := svc.CreateHandoff(ctx, req)
	if err != nil {
		t.Fatalf("second CreateHandoff: %v", err)
	}
	if h1.ID != h2.ID {
		t.Errorf("idempotent: want same handoff ID, got %s vs %s", h1.ID, h2.ID)
	}
	if len(handoffs.store) != 1 {
		t.Errorf("want 1 handoff in store, got %d", len(handoffs.store))
	}
}

func TestNopSupervisor_TerminateReturnsNil(t *testing.T) {
	nop := appregistry.NopAgentProcessSupervisor{}
	if err := nop.Terminate(context.Background(), "any-id"); err != nil {
		t.Errorf("NopSupervisor.Terminate: want nil, got %v", err)
	}
	alive, err := nop.IsAlive(context.Background(), "any-id")
	if err != nil || alive {
		t.Errorf("NopSupervisor.IsAlive: want (false,nil), got (%v,%v)", alive, err)
	}
}
