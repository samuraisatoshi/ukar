package httpapi_test

// CD-GRILL-ME-GATE: HTTP-level tests proving the grill-me-reviewed gate is
// wired into kanban.grooming-validate on the same eligibility bar as
// antithesis-reviewed (medium+ complexity dimension) — created alongside it,
// absent below the threshold, and never blocking a fast-track card (which
// never reaches this handler at all).

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestGroomingValidate_GrillMeGate_TriggersOnMediumDimension: a medium-
// dimension card gets BOTH antithesis-reviewed and grill-me-reviewed —
// same trigger, two independent requirements.
func TestGroomingValidate_GrillMeGate_TriggersOnMediumDimension(t *testing.T) {
	t.Parallel()

	classifierResp := `{
		"requires_sdd_tla": false,
		"reason": "moderate risk",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none", "state_machine": "medium", "distribution": "none",
			"security": "none", "data_integrity": "none", "algorithmic": "none"
		}
	}`
	antithesisResp := `{"refuted":true,"findings":["premise already invalidated by existing work"],"confidence":0.8}`
	reasoner := &sequencedInference{responses: []string{classifierResp, antithesisResp}}
	gates := &recordingGateRepo{}
	srv := buildAntithesisServer(t, reasoner, gates)
	defer srv.Close()

	resp := postGroomingValidate(t, srv, "CD-GRILLGATE-1")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got struct {
		Blocked bool `json:"blocked"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if !gates.has("grill-me-reviewed") {
		t.Error("grill-me-reviewed gate was not created for a medium-dimension card")
	}
	if !gates.has("antithesis-reviewed") {
		t.Error("antithesis-reviewed should still fire alongside grill-me-reviewed (same trigger)")
	}
	if !got.Blocked {
		t.Error("card must be blocked while grill-me-reviewed is pending")
	}
}

// TestGroomingValidate_GrillMeGate_NotTriggeredOnLowComplexity: an all-none
// complexity profile must never create grill-me-reviewed.
func TestGroomingValidate_GrillMeGate_NotTriggeredOnLowComplexity(t *testing.T) {
	t.Parallel()

	classifierResp := `{
		"requires_sdd_tla": false,
		"reason": "simple CRUD card",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none", "state_machine": "none", "distribution": "none",
			"security": "none", "data_integrity": "none", "algorithmic": "none"
		}
	}`
	reasoner := &sequencedInference{responses: []string{classifierResp}}
	gates := &recordingGateRepo{}
	srv := buildAntithesisServer(t, reasoner, gates)
	defer srv.Close()

	resp := postGroomingValidate(t, srv, "CD-GRILLGATE-2")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	if gates.has("grill-me-reviewed") {
		t.Error("grill-me-reviewed gate must not be created for an all-none complexity profile")
	}
}
