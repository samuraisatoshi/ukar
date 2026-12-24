//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// agBoot returns agentregistry repos backed by a fresh PG container.
// Delegates container lifecycle to kbBoot (defined in pg_card_repo_integration_test.go).
func agBoot(t *testing.T) (
	*postgres.PgAgentProfileRepo,
	*postgres.PgAgentInstanceRepo,
	*postgres.PgHandoffRepo,
) {
	t.Helper()
	pool := kbBoot(t)
	return postgres.NewPgAgentProfileRepo(pool),
		postgres.NewPgAgentInstanceRepo(pool),
		postgres.NewPgHandoffRepo(pool)
}

// seedProfile inserts a minimal profile required by FK constraints.
func seedProfile(t *testing.T, profiles *postgres.PgAgentProfileRepo, id string) {
	t.Helper()
	p := agentregistry.AgentProfile{
		ID:           agentregistry.AgentProfileID(id),
		Role:         agentregistry.RoleSpecialist,
		Status:       agentregistry.StatusActive,
		Capabilities: []string{"code-review"},
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	if err := profiles.Save(context.Background(), p); err != nil {
		t.Fatalf("seed profile %q: %v", id, err)
	}
}

func TestPgAgentInstanceRepo_SaveAndFind(t *testing.T) {
	profiles, instances, _ := agBoot(t)
	ctx := context.Background()
	seedProfile(t, profiles, "spec-agent")

	inst := agentregistry.AgentInstance{
		ID:              agentregistry.InstanceID("550e8400-e29b-41d4-a716-446655440010"),
		ProfileID:       "spec-agent",
		Endpoint:        "http://localhost:9001",
		Status:          agentregistry.InstanceStatusHealthy,
		CurrentLoad:     3,
		LastHeartbeatAt: time.Now().UTC(),
		RegisteredAt:    time.Now().UTC(),
	}

	if err := instances.Save(ctx, inst); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := instances.FindByID(ctx, inst.ID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.Endpoint != inst.Endpoint || got.CurrentLoad != 3 {
		t.Errorf("mismatch: %+v", got)
	}
}

func TestPgAgentInstanceRepo_FindLeastLoaded(t *testing.T) {
	profiles, instances, _ := agBoot(t)
	ctx := context.Background()
	seedProfile(t, profiles, "code-agent")

	for i, load := range []int{5, 1, 8} {
		id := agentregistry.InstanceID("550e8400-e29b-41d4-a716-44665544001" + string(rune('0'+i)))
		inst := agentregistry.AgentInstance{
			ID:              id,
			ProfileID:       "code-agent",
			Endpoint:        "http://localhost:900" + string(rune('1'+i)),
			Status:          agentregistry.InstanceStatusHealthy,
			CurrentLoad:     load,
			LastHeartbeatAt: time.Now().UTC(),
			RegisteredAt:    time.Now().UTC(),
		}
		if err := instances.Save(ctx, inst); err != nil {
			t.Fatalf("save inst %d: %v", i, err)
		}
	}

	// FindLeastLoaded must return the instance with load=1.
	got, err := instances.FindLeastLoaded(ctx, "code-review")
	if err != nil {
		t.Fatalf("FindLeastLoaded: %v", err)
	}
	if got.CurrentLoad != 1 {
		t.Errorf("want load 1, got %d", got.CurrentLoad)
	}
}

func TestPgHandoffRepo_FindPendingTimedOut(t *testing.T) {
	profiles, instances, handoffs := agBoot(t)
	ctx := context.Background()
	seedProfile(t, profiles, "orch-agent")

	instID := agentregistry.InstanceID("550e8400-e29b-41d4-a716-446655440020")
	_ = instances.Save(ctx, agentregistry.AgentInstance{
		ID:              instID,
		ProfileID:       "orch-agent",
		Endpoint:        "http://localhost:9010",
		Status:          agentregistry.InstanceStatusHealthy,
		LastHeartbeatAt: time.Now().UTC(),
		RegisteredAt:    time.Now().UTC(),
	})

	past := time.Now().UTC().Add(-5 * time.Minute)
	future := time.Now().UTC().Add(5 * time.Minute)

	timedOut := agentregistry.HandoffRequest{
		ID:               agentregistry.HandoffID("550e8400-e29b-41d4-a716-446655440030"),
		WorkItemID:       "CD-100",
		TargetInstanceID: instID,
		Instructions:     "work",
		Status:           agentregistry.HandoffStatusPending,
		SentAt:           past,
		AckDeadline:      past, // expired
	}
	notTimedOut := agentregistry.HandoffRequest{
		ID:               agentregistry.HandoffID("550e8400-e29b-41d4-a716-446655440031"),
		WorkItemID:       "CD-101",
		TargetInstanceID: instID,
		Instructions:     "work",
		Status:           agentregistry.HandoffStatusPending,
		SentAt:           time.Now().UTC(),
		AckDeadline:      future,
	}

	for _, h := range []agentregistry.HandoffRequest{timedOut, notTimedOut} {
		if err := handoffs.Save(ctx, h); err != nil {
			t.Fatalf("save handoff: %v", err)
		}
	}

	expired, err := handoffs.FindPendingTimedOut(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("FindPendingTimedOut: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != timedOut.ID {
		t.Errorf("want 1 timed-out handoff, got %d: %v", len(expired), expired)
	}
}
