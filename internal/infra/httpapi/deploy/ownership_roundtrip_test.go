package deployhttp

// ownership_roundtrip_test.go — EP-117 W1: the shared-governance markers survive
// the JSONB payload round-trip (how deploy manifests are persisted) and the
// manifestDTO wire round-trip.

import (
	"encoding/json"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

func TestManifest_OwnershipPayloadRoundTrip(t *testing.T) {
	m := deploy.Manifest{
		Service: "client-portal",
		Env:     deploy.Env("staging"),
		Ownership: shared.Ownership{
			OwnerWorkspaceID: "CLIENT-PORTAL",
			Consumers:        []string{"CLIENT-PORTAL", "demo-web"},
			PlatformOwned:    false,
		},
	}
	// Manifests persist as a JSONB payload = json.Marshal(m).
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got deploy.Manifest
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.OwnerWorkspaceID != "CLIENT-PORTAL" {
		t.Fatalf("owner not preserved: %q", got.OwnerWorkspaceID)
	}
	if len(got.Consumers) != 2 || got.Consumers[1] != "demo-web" {
		t.Fatalf("consumers not preserved: %+v", got.Consumers)
	}
	// Ownership markers persist flat (snake_case) in the payload.
	var flat map[string]any
	_ = json.Unmarshal(raw, &flat)
	if _, ok := flat["owner_workspace_id"]; !ok {
		t.Fatalf("owner_workspace_id must be a flat payload key; got %v", flat)
	}
}

func TestManifest_OwnershipDTORoundTrip(t *testing.T) {
	m := deploy.Manifest{
		Service:   "shared-vpc",
		Env:       deploy.Env("prod"),
		Ownership: shared.Ownership{OwnerWorkspaceID: "ORCH", PlatformOwned: true},
	}
	dto := toManifestDTO(m)
	back := fromManifestDTO(dto)
	if back.OwnerWorkspaceID != "ORCH" || !back.PlatformOwned {
		t.Fatalf("ownership not preserved through DTO: %+v", back.Ownership)
	}
}
