//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// CD-753: inbox durável A2A. Valida as invariantes da FS-CD753:
// Durability (persist+drain), Ordering (seq), Ack-idempotence (re-drain vazio),
// Isolation (outra instância não vê).
func TestAgentInboxAppendDrainIdempotent(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgAgentInboxRepo(pool)
	const inst = agentregistry.InstanceID("inst-a2a-A")

	if err := repo.Append(ctx, inst, 1, "msg-1", nil); err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if err := repo.Append(ctx, inst, 2, "msg-2", nil); err != nil {
		t.Fatalf("append 2: %v", err)
	}


	// Durability + Ordering: drena os 2 em ordem de seq.
	got, err := repo.DrainPending(ctx, inst)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(got))
	}
	if got[0].Payload != "msg-1" || got[1].Payload != "msg-2" {
		t.Fatalf("ordering wrong: %+v", got)
	}

	// Ack-idempotence: segundo drain não retorna nada (já acked).
	again, err := repo.DrainPending(ctx, inst)
	if err != nil {
		t.Fatalf("re-drain: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("expected 0 on re-drain (acked), got %d", len(again))
	}

	// Isolation: outra instância não vê a mensagem.
	other, err := repo.DrainPending(ctx, agentregistry.InstanceID("inst-a2a-B"))
	if err != nil {
		t.Fatalf("drain B: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("isolation: inst-B saw %d messages", len(other))
	}
}
