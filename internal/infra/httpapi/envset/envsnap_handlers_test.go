package envsethttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// ── test doubles ──────────────────────────────────────────────────────────────

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

var testEpoch = time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)

// stubConfigRepo is an in-memory EnvConfigRepo for tests.
type stubConfigRepo struct {
	byID   map[string]envsnap.EnvConfig
	byName map[string]envsnap.EnvConfig
}

func newStubConfigRepo() *stubConfigRepo {
	return &stubConfigRepo{
		byID:   make(map[string]envsnap.EnvConfig),
		byName: make(map[string]envsnap.EnvConfig),
	}
}

func (r *stubConfigRepo) Save(_ context.Context, cfg envsnap.EnvConfig) error {
	key := cfg.WorkspaceID() + "|" + cfg.Name()
	if _, exists := r.byName[key]; exists {
		return nil // ON CONFLICT DO NOTHING
	}
	r.byID[string(cfg.ID())] = cfg
	r.byName[key] = cfg
	return nil
}

func (r *stubConfigRepo) FindByID(_ context.Context, id envsnap.EnvConfigID, workspaceID string) (envsnap.EnvConfig, error) {
	cfg, ok := r.byID[string(id)]
	if !ok || cfg.WorkspaceID() != workspaceID {
		return envsnap.EnvConfig{}, envsnap.ErrConfigNotFound
	}
	return cfg, nil
}

func (r *stubConfigRepo) FindByName(_ context.Context, name, workspaceID string) (envsnap.EnvConfig, error) {
	key := workspaceID + "|" + name
	cfg, ok := r.byName[key]
	if !ok {
		return envsnap.EnvConfig{}, envsnap.ErrConfigNotFound
	}
	return cfg, nil
}

func (r *stubConfigRepo) ListByWorkspace(_ context.Context, workspaceID string, _ bool) ([]envsnap.EnvConfig, error) {
	return nil, nil
}

func (r *stubConfigRepo) Update(_ context.Context, cfg envsnap.EnvConfig) error {
	if _, ok := r.byID[string(cfg.ID())]; !ok {
		return envsnap.ErrConfigNotFound
	}
	key := cfg.WorkspaceID() + "|" + cfg.Name()
	r.byID[string(cfg.ID())] = cfg
	r.byName[key] = cfg
	return nil
}

// stubSnapshotRepo is an in-memory EnvSnapshotRepo for tests.
type stubSnapshotRepo struct {
	byHash   map[string]envsnap.EnvSnapshot
	byConfig map[string][]envsnap.EnvSnapshot // ordered by append (ascending seq)
	seq      int64
}

func newStubSnapshotRepo() *stubSnapshotRepo {
	return &stubSnapshotRepo{
		byHash:   make(map[string]envsnap.EnvSnapshot),
		byConfig: make(map[string][]envsnap.EnvSnapshot),
	}
}

func (r *stubSnapshotRepo) Append(_ context.Context, snap envsnap.EnvSnapshot) (int64, error) {
	if _, exists := r.byHash[string(snap.Hash())]; exists {
		return 0, envsnap.ErrSnapshotAlreadyExists
	}
	r.seq++
	stored := envsnap.RehydrateEnvSnapshot(snap.Hash(), snap.EnvConfigID(), r.seq, snap.Entries(), snap.CreatedAt())
	r.byHash[string(snap.Hash())] = stored
	cid := string(snap.EnvConfigID())
	r.byConfig[cid] = append(r.byConfig[cid], stored)
	return r.seq, nil
}

func (r *stubSnapshotRepo) FindByHash(_ context.Context, hash envsnap.SnapshotHash, _ envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	s, ok := r.byHash[string(hash)]
	if !ok {
		return envsnap.EnvSnapshot{}, envsnap.ErrSnapshotNotFound
	}
	return s, nil
}

func (r *stubSnapshotRepo) FindLatest(_ context.Context, configID envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	snaps := r.byConfig[string(configID)]
	if len(snaps) == 0 {
		return envsnap.EnvSnapshot{}, envsnap.ErrSnapshotNotFound
	}
	return snaps[len(snaps)-1], nil // last appended = highest seq
}

func (r *stubSnapshotRepo) ListByConfig(_ context.Context, configID envsnap.EnvConfigID, limit int, cursor *envsnap.SnapshotCursor) ([]envsnap.EnvSnapshot, *envsnap.SnapshotCursor, error) {
	all := r.byConfig[string(configID)]
	// Reverse to get DESC seq order
	result := make([]envsnap.EnvSnapshot, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		s := all[i]
		if cursor != nil && s.Seq() >= cursor.Seq {
			continue
		}
		result = append(result, s)
		if len(result) == limit+1 {
			break
		}
	}
	var next *envsnap.SnapshotCursor
	if len(result) > limit {
		last := result[limit-1]
		next = &envsnap.SnapshotCursor{Seq: last.Seq(), Hash: last.Hash()}
		result = result[:limit]
	}
	return result, next, nil
}

// stubHasher always returns a fixed hash based on key count (for simplicity).
type stubHasher struct{}

func (stubHasher) CanonicalHash(entries []envsnap.EnvEntry) (envsnap.SnapshotHash, error) {
	// Deterministic: hash is based on count as a stand-in for real SHA-256
	counts := len(entries)
	hex64 := "a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20"
	if counts > 0 {
		hex64 = "b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20"
	}
	return envsnap.SnapshotHash(hex64), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func newEnvHandlers() *EnvSnapHandlers {
	return NewEnvSnapHandlers(newStubConfigRepo(), newStubSnapshotRepo(), stubHasher{}, fixedClock{t: testEpoch})
}

func envPost(h *EnvSnapHandlers, path string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(w, req)
	return w
}

// ── envset-create ─────────────────────────────────────────────────────────────

func TestEnvCreate_Success(t *testing.T) {
	h := newEnvHandlers()
	w := envPost(h, "/tools/envset-create", map[string]any{
		"workspace_id": "ws-1",
		"name":         "production",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["config_id"] == "" {
		t.Error("config_id must be set")
	}
	if resp["already_existed"] != false {
		t.Error("already_existed must be false for new config")
	}
}

func TestEnvCreate_Idempotent(t *testing.T) {
	h := newEnvHandlers()
	body := map[string]any{"workspace_id": "ws-1", "name": "production"}
	envPost(h, "/tools/envset-create", body)
	w := envPost(h, "/tools/envset-create", body)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200 on second create, got %d", w.Code)
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["already_existed"] != true {
		t.Error("second create must return already_existed:true")
	}
}

func TestEnvCreate_MissingWorkspace(t *testing.T) {
	h := newEnvHandlers()
	w := envPost(h, "/tools/envset-create", map[string]any{"name": "prod"})
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", w.Code)
	}
}

// ── envset-snapshot ───────────────────────────────────────────────────────────

func TestEnvSnapshot_NoVarsInResponse(t *testing.T) {
	h := newEnvHandlers()
	// Create config first
	envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	var createResp map[string]any
	w0 := envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	_ = json.Unmarshal(w0.Body.Bytes(), &createResp)
	configID := createResp["config_id"].(string)

	w := envPost(h, "/tools/envset-snapshot", map[string]any{
		"workspace_id": "ws-1",
		"config_id":    configID,
		"vars":         map[string]string{"DB_PASSWORD": "secret", "APP_PORT": "8080"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	// SEC: response must not contain vars
	if _, hasVars := resp["vars"]; hasVars {
		t.Error("envset-snapshot response must not contain vars field")
	}
	if resp["snapshot_hash"] == nil {
		t.Error("snapshot_hash must be present")
	}
	if resp["key_count"] == nil {
		t.Error("key_count must be present")
	}
}

func TestEnvSnapshot_Idempotent(t *testing.T) {
	h := newEnvHandlers()
	envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	var cr map[string]any
	w0 := envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	_ = json.Unmarshal(w0.Body.Bytes(), &cr)
	configID := cr["config_id"].(string)

	body := map[string]any{"workspace_id": "ws-1", "config_id": configID, "vars": map[string]string{"A": "1"}}
	w1 := envPost(h, "/tools/envset-snapshot", body)
	w2 := envPost(h, "/tools/envset-snapshot", body)

	var r1, r2 map[string]any
	_ = json.Unmarshal(w1.Body.Bytes(), &r1)
	_ = json.Unmarshal(w2.Body.Bytes(), &r2)

	if r2["already_existed"] != true {
		t.Error("second snapshot with same vars must return already_existed:true")
	}
	if r1["snapshot_hash"] != r2["snapshot_hash"] {
		t.Error("same content must produce same hash")
	}
}

// ── envset-get ────────────────────────────────────────────────────────────────

func TestEnvGet_SensitiveKeysMasked(t *testing.T) {
	h := newEnvHandlers()
	envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	var cr map[string]any
	w0 := envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	_ = json.Unmarshal(w0.Body.Bytes(), &cr)
	configID := cr["config_id"].(string)

	// Create snapshot with sensitive key
	ws := envPost(h, "/tools/envset-snapshot", map[string]any{
		"workspace_id": "ws-1",
		"config_id":    configID,
		"vars":         map[string]string{"DB_PASSWORD": "supersecret", "APP_PORT": "9000"},
	})
	var sr map[string]any
	_ = json.Unmarshal(ws.Body.Bytes(), &sr)
	snapHash := sr["snapshot_hash"].(string)

	wg := envPost(h, "/tools/envset-get", map[string]any{
		"workspace_id":  "ws-1",
		"config_id":     configID,
		"snapshot_hash": snapHash,
	})
	if wg.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", wg.Code, wg.Body.String())
	}
	var gr map[string]any
	_ = json.Unmarshal(wg.Body.Bytes(), &gr)

	vars, ok := gr["vars"].(map[string]any)
	if !ok {
		t.Fatal("vars field must be present in envset-get response")
	}
	if vars["DB_PASSWORD"] != "***" {
		t.Errorf("DB_PASSWORD must be masked, got %q", vars["DB_PASSWORD"])
	}
	if vars["APP_PORT"] == "***" {
		t.Error("APP_PORT must NOT be masked")
	}
}

// ── envset-delete ─────────────────────────────────────────────────────────────

func TestEnvDelete_RequiresConfirm(t *testing.T) {
	h := newEnvHandlers()
	envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	var cr map[string]any
	w0 := envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	_ = json.Unmarshal(w0.Body.Bytes(), &cr)
	configID := cr["config_id"].(string)

	w := envPost(h, "/tools/envset-delete", map[string]any{
		"workspace_id": "ws-1",
		"config_id":    configID,
		// confirm omitted → false
	})
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 without confirm, got %d", w.Code)
	}
}

func TestEnvDelete_SoftDelete_SnapshotsPreserved(t *testing.T) {
	h := newEnvHandlers()
	envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	var cr map[string]any
	w0 := envPost(h, "/tools/envset-create", map[string]any{"workspace_id": "ws-1", "name": "prod"})
	_ = json.Unmarshal(w0.Body.Bytes(), &cr)
	configID := cr["config_id"].(string)

	w := envPost(h, "/tools/envset-delete", map[string]any{
		"workspace_id": "ws-1",
		"config_id":    configID,
		"confirm":      true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["snapshots_preserved"] == nil {
		t.Error("snapshots_preserved field must be present")
	}
	if resp["deleted_at"] == nil {
		t.Error("deleted_at must be present in delete response")
	}
}

// ── envset-list ───────────────────────────────────────────────────────────────

func TestEnvList_WrongWorkspace_EmptyList(t *testing.T) {
	h := newEnvHandlers()
	// Workspace mismatch → empty list, not 403
	w := envPost(h, "/tools/envset-list", map[string]any{
		"workspace_id": "ws-wrong",
		"config_id":    "12345678-1234-4234-89ab-123456789abc",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	snaps, ok := resp["snapshots"].([]any)
	if !ok || len(snaps) != 0 {
		t.Error("wrong workspace must return empty snapshots list")
	}
}
