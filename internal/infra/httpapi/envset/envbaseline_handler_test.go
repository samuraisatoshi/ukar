package envsethttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// baselinePost posts JSON to envset-baseline and returns the recorder.
func baselinePost(h *EnvBaselineHandlers, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/tools/envset-baseline", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// setupBaselineEnv creates a config + snapshot ready for baseline tests.
// Returns (configID, snapshotHash).
func setupBaselineEnv(t *testing.T, cfgRepo *stubConfigRepo, snapRepo *stubSnapshotRepo) (string, string) {
	t.Helper()
	clk := fixedClock{t: testEpoch}
	cfgID := "12345678-1234-4234-89ab-123456789abc"
	cfg, _ := envsnap.NewEnvConfig(envsnap.EnvConfigID(cfgID), "ws-1", "prod", clk)
	_ = cfgRepo.Save(context.Background(), cfg)

	hash := envsnap.SnapshotHash("a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	snap, _ := envsnap.NewEnvSnapshot(hash, cfg.ID(), nil, clk)
	_, _ = snapRepo.Append(context.Background(), snap)

	return cfgID, string(hash)
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestEnvBaseline_SetBaseline_Success(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfgID, snapHash := setupBaselineEnv(t, cfgRepo, snapRepo)

	h := NewEnvBaselineHandlers(cfgRepo, snapRepo, fixedClock{t: testEpoch})
	w := baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": snapHash,
		"reason":        "promote staging snapshot to baseline",
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["new_baseline_hash"] != snapHash {
		t.Errorf("new_baseline_hash must be %q, got %v", snapHash, resp["new_baseline_hash"])
	}
	if resp["old_baseline_hash"] != nil {
		t.Error("old_baseline_hash must be null for first baseline set")
	}
}

func TestEnvBaseline_ClearBaseline(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfgID, snapHash := setupBaselineEnv(t, cfgRepo, snapRepo)
	h := NewEnvBaselineHandlers(cfgRepo, snapRepo, fixedClock{t: testEpoch})

	// First set a baseline
	baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": snapHash,
		"reason":        "initial baseline",
	})

	// Now clear it (snapshot_hash=null)
	w := baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": nil,
		"reason":        "clearing baseline for reset",
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200 on clear, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["new_baseline_hash"] != nil {
		t.Error("new_baseline_hash must be null after clear")
	}
	if resp["old_baseline_hash"] != snapHash {
		t.Errorf("old_baseline_hash must be the previous hash %q, got %v", snapHash, resp["old_baseline_hash"])
	}
}

func TestEnvBaseline_EmptyReason_Returns400(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfgID, snapHash := setupBaselineEnv(t, cfgRepo, snapRepo)

	h := NewEnvBaselineHandlers(cfgRepo, snapRepo, fixedClock{t: testEpoch})
	w := baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": snapHash,
		// reason omitted
	})

	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 for empty reason, got %d", w.Code)
	}
}

func TestEnvBaseline_SnapshotFromOtherConfig_Returns422(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfgID, _ := setupBaselineEnv(t, cfgRepo, snapRepo)

	// A hash that belongs to a DIFFERENT config (not stored under cfgID)
	foreignHash := "b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20"

	h := NewEnvBaselineHandlers(cfgRepo, snapRepo, fixedClock{t: testEpoch})
	w := baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": foreignHash,
		"reason":        "trying to reference another config's snapshot",
	})

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("want 422 for foreign snapshot hash, got %d: %s", w.Code, w.Body.String())
	}
}

func TestEnvBaseline_MissingReason_Returns400(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfgID, snapHash := setupBaselineEnv(t, cfgRepo, snapRepo)

	h := NewEnvBaselineHandlers(cfgRepo, snapRepo, fixedClock{t: testEpoch})
	w := baselinePost(h, map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     cfgID,
		"snapshot_hash": snapHash,
		"reason":        "", // explicitly empty
	})

	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 for empty reason string, got %d", w.Code)
	}
}
