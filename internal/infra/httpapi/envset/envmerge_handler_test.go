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

// stubMergeResRepo is a no-op in-memory EnvMergeResolutionRepo for tests.
type stubMergeResRepo struct {
	saved map[string]map[envsnap.EnvKey]string
}

func newStubMergeResRepo() *stubMergeResRepo {
	return &stubMergeResRepo{saved: make(map[string]map[envsnap.EnvKey]string)}
}

func (r *stubMergeResRepo) Save(_ context.Context, hash envsnap.SnapshotHash, res map[envsnap.EnvKey]string) error {
	r.saved[string(hash)] = res
	return nil
}

func (r *stubMergeResRepo) FindBySnapshot(_ context.Context, hash envsnap.SnapshotHash) (map[envsnap.EnvKey]string, error) {
	return r.saved[string(hash)], nil
}

// mergePost posts JSON to envset-merge and returns the recorder.
func mergePost(h *EnvMergeHandlers, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/tools/envset-merge", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

const (
	targetCfgID = "12345678-1234-4234-89ab-123456789abc"
	sourceCfgID = "22345678-1234-4234-89ab-123456789abc"
)

// setupMergeEnv creates a target config with target snapshot + separate source config with source snapshot.
// Returns (targetConfigID, sourceConfigID, sourceHash, targetSeq).
func setupMergeEnv(t *testing.T, cfgRepo *stubConfigRepo, snapRepo *stubSnapshotRepo, targetVars, sourceVars map[string]string) (string, string, string, int64) {
	t.Helper()
	clk := fixedClock{t: testEpoch}

	// Target config + snapshot
	targetCfg, _ := envsnap.NewEnvConfig(envsnap.EnvConfigID(targetCfgID), "ws-1", "prod", clk)
	_ = cfgRepo.Save(context.Background(), targetCfg)
	targetEntries := makeEntries(t, targetVars)
	targetHash := envsnap.SnapshotHash("a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	targetSnap, _ := envsnap.NewEnvSnapshot(targetHash, targetCfg.ID(), targetEntries, clk)
	seq, _ := snapRepo.Append(context.Background(), targetSnap)

	// Source config + snapshot (separate config avoids FindLatest interference)
	sourceCfg, _ := envsnap.NewEnvConfig(envsnap.EnvConfigID(sourceCfgID), "ws-1", "staging", clk)
	_ = cfgRepo.Save(context.Background(), sourceCfg)
	sourceEntries := makeEntries(t, sourceVars)
	sourceHash := envsnap.SnapshotHash("b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")
	sourceSnap, _ := envsnap.NewEnvSnapshot(sourceHash, sourceCfg.ID(), sourceEntries, clk)
	_, _ = snapRepo.Append(context.Background(), sourceSnap)

	return targetCfgID, sourceCfgID, string(sourceHash), seq
}

func makeEntries(t *testing.T, vars map[string]string) []envsnap.EnvEntry {
	t.Helper()
	entries := make([]envsnap.EnvEntry, 0, len(vars))
	for k, v := range vars {
		e, err := envsnap.NewEnvEntry(envsnap.EnvKey(k), v, envsnap.IsSensitiveKey(k))
		if err != nil {
			t.Fatalf("makeEntries %q: %v", k, err)
		}
		entries = append(entries, e)
	}
	return entries
}

func newMergeHandler(cfgRepo *stubConfigRepo, snapRepo *stubSnapshotRepo) *EnvMergeHandlers {
	return NewEnvMergeHandlers(cfgRepo, snapRepo, newStubMergeResRepo(), stubHasher{}, fixedClock{t: testEpoch})
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestEnvMerge_Additive_ConflictPreservesTarget(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"PORT": "5432", "HOST": "localhost"},
		map[string]string{"PORT": "5433", "DEBUG": "true"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "additive",
		"expected_seq":     targetSeq,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if _, hasVars := resp["vars"]; hasVars {
		t.Error("response must not contain vars")
	}
	if resp["new_snapshot_hash"] == nil {
		t.Error("new_snapshot_hash must be present")
	}
}

func TestEnvMerge_Selective_UnresolvedConflict_Returns422(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"PORT": "5432"},
		map[string]string{"PORT": "5433"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "selective",
		"expected_seq":     targetSeq,
		// no resolutions → conflict
	})

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("want 422 for unresolved conflict, got %d: %s", w.Code, w.Body.String())
	}
}

func TestEnvMerge_OptimisticLock_WrongSeq_Returns409(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"PORT": "5432"},
		map[string]string{"DEBUG": "true"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "additive",
		"expected_seq":     targetSeq + 99, // wrong seq
	})

	if w.Code != http.StatusConflict {
		t.Errorf("want 409 version_conflict, got %d: %s", w.Code, w.Body.String())
	}
}

func TestEnvMerge_DryRun_NoInsert(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"PORT": "5432"},
		map[string]string{"DEBUG": "true"},
	)
	initialCount := len(snapRepo.byHash)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "additive",
		"expected_seq":     targetSeq,
		"dry_run":          true,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200 dry_run, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["dry_run"] != true {
		t.Error("dry_run flag must be true in response")
	}
	if len(snapRepo.byHash) != initialCount {
		t.Error("dry_run must not insert any snapshot")
	}
}

func TestEnvMerge_ResponseNeverContainsVars(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"APP_PORT": "8080"},
		map[string]string{"DEBUG": "true"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "overwrite",
		"expected_seq":     targetSeq,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if _, hasVars := raw["vars"]; hasVars {
		t.Error("SEC: envset-merge response must never contain vars field")
	}
}

func TestEnvMerge_InvalidStrategy_Returns400(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"A": "1"}, map[string]string{"B": "2"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "bogus", // unrecognised strategy
		"expected_seq":     targetSeq,
	})

	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 for invalid strategy, got %d", w.Code)
	}
}

// TestEnvMerge_Deep_AliasOfSelective_Succeeds verifies CD-339: "deep" is a valid
// input alias of "selective". With non-overlapping keys there is no conflict, so
// the merge succeeds (200) and echoes the requested strategy.
func TestEnvMerge_Deep_AliasOfSelective_Succeeds(t *testing.T) {
	cfgRepo := newStubConfigRepo()
	snapRepo := newStubSnapshotRepo()
	tgtID, srcID, sourceHash, targetSeq := setupMergeEnv(t, cfgRepo, snapRepo,
		map[string]string{"PORT": "5432"},
		map[string]string{"DEBUG": "true"},
	)

	h := newMergeHandler(cfgRepo, snapRepo)
	w := mergePost(h, map[string]any{
		"workspace_id":     "ws-1",
		"target_config_id": tgtID,
		"source_config_id": srcID,
		"source_hash":      sourceHash,
		"strategy":         "deep",
		"expected_seq":     targetSeq,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200 for deep (selective alias), got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["strategy_used"] != "deep" {
		t.Errorf("strategy_used should echo \"deep\", got %v", resp["strategy_used"])
	}
}
