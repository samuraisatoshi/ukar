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

// statusPost is a test helper that posts JSON to envset-status and returns the recorder.
func statusPost(h *EnvStatusHandlers, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/tools/envset-status", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

// seedConfig creates and saves a config in the stub repos.
func seedConfig(t *testing.T, cfgRepo *stubConfigRepo, id, workspaceID, name string) envsnap.EnvConfig {
	t.Helper()
	clk := fixedClock{t: testEpoch}
	cfg, err := envsnap.NewEnvConfig(envsnap.EnvConfigID(id), workspaceID, name, clk)
	if err != nil {
		t.Fatalf("NewEnvConfig: %v", err)
	}
	_ = cfgRepo.Save(context.Background(), cfg)
	return cfg
}

const testCfgID = "12345678-1234-4234-89ab-123456789abc"

// ── envset-status: drift states ───────────────────────────────────────────────

func TestEnvStatus_NoSnapshots(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	seedConfig(t, cfgRepo, testCfgID, "ws-1", "prod")

	h := NewEnvStatusHandlers(cfgRepo, snapRepo)
	w := statusPost(h, map[string]any{"workspace_id": "ws-1", "config_id": testCfgID})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	drift := resp["drift"].(map[string]any)
	if drift["status"] != "no_snapshots" {
		t.Errorf("want drift.status=no_snapshots, got %q", drift["status"])
	}
}

func TestEnvStatus_NoBaseline(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfg := seedConfig(t, cfgRepo, testCfgID, "ws-1", "prod")
	clk := fixedClock{t: testEpoch}

	hash := envsnap.SnapshotHash("a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	snap, _ := envsnap.NewEnvSnapshot(hash, cfg.ID(), nil, clk)
	_, _ = snapRepo.Append(context.Background(), snap)

	h := NewEnvStatusHandlers(cfgRepo, snapRepo)
	w := statusPost(h, map[string]any{"workspace_id": "ws-1", "config_id": testCfgID})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	drift := resp["drift"].(map[string]any)
	if drift["status"] != "no_baseline" {
		t.Errorf("want drift.status=no_baseline, got %q", drift["status"])
	}
	if resp["current_snapshot"] == nil {
		t.Error("current_snapshot must be present when snapshot exists")
	}
}

func TestEnvStatus_Drift_SensitiveKeysMasked(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfg := seedConfig(t, cfgRepo, testCfgID, "ws-1", "prod")
	clk := fixedClock{t: testEpoch}

	baseHash := envsnap.SnapshotHash("a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	baseEntry, _ := envsnap.NewEnvEntry("DB_PASSWORD", "old_secret", true)
	baseSnap, _ := envsnap.NewEnvSnapshot(baseHash, cfg.ID(), []envsnap.EnvEntry{baseEntry}, clk)
	_, _ = snapRepo.Append(context.Background(), baseSnap)

	currHash := envsnap.SnapshotHash("b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	currEntry, _ := envsnap.NewEnvEntry("DB_PASSWORD", "new_secret", true)
	currSnap, _ := envsnap.NewEnvSnapshot(currHash, cfg.ID(), []envsnap.EnvEntry{currEntry}, clk)
	_, _ = snapRepo.Append(context.Background(), currSnap)

	// Set baseline via Update
	cfg2, _ := cfgRepo.FindByID(context.Background(), cfg.ID(), "ws-1")
	_ = cfg2.SetBaseline(baseHash, clk)
	_ = cfgRepo.Update(context.Background(), cfg2)

	h := NewEnvStatusHandlers(cfgRepo, snapRepo)
	w := statusPost(h, map[string]any{"workspace_id": "ws-1", "config_id": testCfgID})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	drift := resp["drift"].(map[string]any)
	if drift["status"] != "drifted" {
		t.Errorf("want drifted, got %q", drift["status"])
	}
	changed := drift["changed"].([]any)
	if len(changed) != 1 {
		t.Fatalf("expect 1 changed entry, got %d", len(changed))
	}
	entry := changed[0].(map[string]any)
	if entry["baseline_value"] != "***" || entry["current_value"] != "***" {
		t.Errorf("sensitive values must be masked; baseline=%q current=%q",
			entry["baseline_value"], entry["current_value"])
	}
}

func TestEnvStatus_Clean_SameHash(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfg := seedConfig(t, cfgRepo, testCfgID, "ws-1", "prod")
	clk := fixedClock{t: testEpoch}

	hash := envsnap.SnapshotHash("a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	snap, _ := envsnap.NewEnvSnapshot(hash, cfg.ID(), nil, clk)
	_, _ = snapRepo.Append(context.Background(), snap)

	cfg2, _ := cfgRepo.FindByID(context.Background(), cfg.ID(), "ws-1")
	_ = cfg2.SetBaseline(hash, clk)
	_ = cfgRepo.Update(context.Background(), cfg2)

	h := NewEnvStatusHandlers(cfgRepo, snapRepo)
	w := statusPost(h, map[string]any{"workspace_id": "ws-1", "config_id": testCfgID})

	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	drift := resp["drift"].(map[string]any)
	if drift["status"] != "clean" {
		t.Errorf("same hash baseline+current must be clean, got %q", drift["status"])
	}
}

// ── history mode ──────────────────────────────────────────────────────────────

func TestEnvStatus_History_OrderedBySeqDesc(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	cfg := seedConfig(t, cfgRepo, testCfgID, "ws-1", "prod")
	clk := fixedClock{t: testEpoch}

	hashes := []string{
		"a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20",
		"b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20",
		"c948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20",
	}
	for _, h := range hashes {
		s, _ := envsnap.NewEnvSnapshot(envsnap.SnapshotHash(h), cfg.ID(), nil, clk)
		_, _ = snapRepo.Append(context.Background(), s)
	}

	h := NewEnvStatusHandlers(cfgRepo, snapRepo)
	w := statusPost(h, map[string]any{
		"workspace_id": "ws-1",
		"config_id":    testCfgID,
		"history":      true,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	snaps := resp["snapshots"].([]any)
	if len(snaps) != 3 {
		t.Fatalf("expect 3 snapshots, got %d", len(snaps))
	}
	seq0 := snaps[0].(map[string]any)["seq"].(float64)
	seq1 := snaps[1].(map[string]any)["seq"].(float64)
	if seq0 <= seq1 {
		t.Errorf("history must be seq DESC: seq[0]=%v seq[1]=%v", seq0, seq1)
	}
	// No vars in history
	for i, s := range snaps {
		if _, hasVars := s.(map[string]any)["vars"]; hasVars {
			t.Errorf("snapshot[%d] must not expose vars in history", i)
		}
	}
}

func TestEnvStatus_MissingWorkspace_Returns400(t *testing.T) {
	h := NewEnvStatusHandlers(newStubConfigRepo(), newStubSnapshotRepo())
	w := statusPost(h, map[string]any{"config_id": testCfgID})
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", w.Code)
	}
}
