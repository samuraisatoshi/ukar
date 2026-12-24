//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// Regression guard (CD-GATE-DESCRIPTION-NOT-PERSISTED / migration 0146):
// kb_gates never had a description column, so Gate.Description — set by
// kanban.NewGate and relied on by every mandatory gate (grill-me-reviewed,
// grooming-confidence, etc.) to tell the agent what it must do — was
// silently dropped on save and always came back empty from Postgres,
// exactly like the Required bug fixed by migration 0113 above.
func TestPgGateRepoRegisterAndRead_DescriptionRoundTrip(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	cards := postgres.NewPgCardRepo(pool, kbWorkspace)
	gates := postgres.NewPgGateRepo(pool, kbWorkspace)

	if err := cards.SaveCard(ctx, kbTestCard("CD-GDESC-1")); err != nil {
		t.Fatalf("save card: %v", err)
	}

	const wantDescription = "human design elicitation required (deterministic L0): complexity profile medium+ — run /grill-me-ukar or justify not-applicable"
	g, err := kanban.NewGate("CD-GDESC-1", "grooming", "grill-me-reviewed", wantDescription, true, nil)
	if err != nil {
		t.Fatalf("new gate: %v", err)
	}
	if err := gates.SaveGate(ctx, g); err != nil {
		t.Fatalf("save gate: %v", err)
	}

	all, err := gates.ListGates(ctx, "CD-GDESC-1")
	if err != nil || len(all) != 1 {
		t.Fatalf("list gates: n=%d err=%v", len(all), err)
	}
	if all[0].Description != wantDescription {
		t.Errorf("Description must round-trip from Postgres, got %q, want %q", all[0].Description, wantDescription)
	}

	byPhase, err := gates.ListGatesByPhase(ctx, "CD-GDESC-1", "grooming")
	if err != nil || len(byPhase) != 1 {
		t.Fatalf("list by phase: n=%d err=%v", len(byPhase), err)
	}
	if byPhase[0].Description != wantDescription {
		t.Errorf("ListGatesByPhase must also round-trip Description, got %q", byPhase[0].Description)
	}

	// Zero-regression: a gate created with an empty description (the common
	// case for most non-mandatory gates) must still round-trip as an empty
	// string, never NULL/error.
	g2, err := kanban.NewGate("CD-GDESC-1", "doing", "no-description-gate", "", true, nil)
	if err != nil {
		t.Fatalf("new gate 2: %v", err)
	}
	if err := gates.SaveGate(ctx, g2); err != nil {
		t.Fatalf("save gate 2: %v", err)
	}
	doingGates, err := gates.ListGatesByPhase(ctx, "CD-GDESC-1", "doing")
	if err != nil || len(doingGates) != 1 {
		t.Fatalf("list doing gates: n=%d err=%v", len(doingGates), err)
	}
	if doingGates[0].Description != "" {
		t.Errorf("gate created with empty description must round-trip as empty, got %q", doingGates[0].Description)
	}
}
