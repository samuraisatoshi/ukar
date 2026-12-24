//go:build smoke

// Package httpapi_test — in-memory stubs and server helpers for EP-040 smoke tests.
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	envsethttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/envset"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// ── in-memory stubs ───────────────────────────────────────────────────────────

type smokeConfigRepo struct {
	mu    sync.Mutex
	byID  map[string]envsnap.EnvConfig
	byKey map[string]envsnap.EnvConfig // key = name+"|"+workspaceID
}

func newSmokeConfigRepo() *smokeConfigRepo {
	return &smokeConfigRepo{
		byID:  make(map[string]envsnap.EnvConfig),
		byKey: make(map[string]envsnap.EnvConfig),
	}
}

func (r *smokeConfigRepo) Save(_ context.Context, cfg envsnap.EnvConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[string(cfg.ID())] = cfg
	r.byKey[cfg.Name()+"|"+cfg.WorkspaceID()] = cfg
	return nil
}

func (r *smokeConfigRepo) FindByID(_ context.Context, id envsnap.EnvConfigID, ws string) (envsnap.EnvConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cfg, ok := r.byID[string(id)]
	if !ok || cfg.WorkspaceID() != ws {
		return envsnap.EnvConfig{}, envsnap.ErrConfigNotFound
	}
	return cfg, nil
}

func (r *smokeConfigRepo) FindByName(_ context.Context, name, ws string) (envsnap.EnvConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cfg, ok := r.byKey[name+"|"+ws]
	if !ok {
		return envsnap.EnvConfig{}, envsnap.ErrConfigNotFound
	}
	return cfg, nil
}

func (r *smokeConfigRepo) ListByWorkspace(_ context.Context, ws string, _ bool) ([]envsnap.EnvConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []envsnap.EnvConfig
	for _, c := range r.byID {
		if c.WorkspaceID() == ws {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *smokeConfigRepo) Update(_ context.Context, cfg envsnap.EnvConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[string(cfg.ID())] = cfg
	r.byKey[cfg.Name()+"|"+cfg.WorkspaceID()] = cfg
	return nil
}

type smokeSnapRepo struct {
	mu       sync.Mutex
	byHash   map[string]envsnap.EnvSnapshot
	byConfig map[string][]envsnap.EnvSnapshot // ordered by append
	seq      int64
}

func newSmokeSnapRepo() *smokeSnapRepo {
	return &smokeSnapRepo{
		byHash:   make(map[string]envsnap.EnvSnapshot),
		byConfig: make(map[string][]envsnap.EnvSnapshot),
	}
}

func (r *smokeSnapRepo) Append(_ context.Context, snap envsnap.EnvSnapshot) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := string(snap.Hash())
	if _, exists := r.byHash[h]; exists {
		return 0, envsnap.ErrSnapshotAlreadyExists
	}
	r.seq++
	seq := r.seq
	r.byHash[h] = snap
	cfgKey := string(snap.EnvConfigID())
	r.byConfig[cfgKey] = append(r.byConfig[cfgKey], snap)
	return seq, nil
}

func (r *smokeSnapRepo) FindByHash(_ context.Context, hash envsnap.SnapshotHash, cfgID envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byHash[string(hash)]
	if !ok || s.EnvConfigID() != cfgID {
		return envsnap.EnvSnapshot{}, envsnap.ErrSnapshotNotFound
	}
	return s, nil
}

func (r *smokeSnapRepo) FindLatest(_ context.Context, cfgID envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snaps := r.byConfig[string(cfgID)]
	if len(snaps) == 0 {
		return envsnap.EnvSnapshot{}, envsnap.ErrSnapshotNotFound
	}
	return snaps[len(snaps)-1], nil
}

func (r *smokeSnapRepo) ListByConfig(_ context.Context, cfgID envsnap.EnvConfigID, limit int, _ *envsnap.SnapshotCursor) ([]envsnap.EnvSnapshot, *envsnap.SnapshotCursor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.byConfig[string(cfgID)]
	// return in reverse order (newest first)
	out := make([]envsnap.EnvSnapshot, len(src))
	for i, s := range src {
		out[len(src)-1-i] = s
	}
	if len(out) > limit {
		last := out[limit-1]
		out = out[:limit]
		cur := &envsnap.SnapshotCursor{Seq: last.Seq()}
		return out, cur, nil
	}
	return out, nil, nil
}

type smokeMergeResRepo struct {
	mu    sync.Mutex
	saved map[string]map[envsnap.EnvKey]string
}

func newSmokeMergeResRepo() *smokeMergeResRepo {
	return &smokeMergeResRepo{saved: make(map[string]map[envsnap.EnvKey]string)}
}

func (r *smokeMergeResRepo) Save(_ context.Context, hash envsnap.SnapshotHash, res map[envsnap.EnvKey]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saved[string(hash)] = res
	return nil
}

func (r *smokeMergeResRepo) FindBySnapshot(_ context.Context, hash envsnap.SnapshotHash) (map[envsnap.EnvKey]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saved[string(hash)], nil
}

type smokeFixClk struct{ t time.Time }

func (c smokeFixClk) Now() time.Time { return c.t }

var smokeEpoch040 = time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)

// ── server setup ──────────────────────────────────────────────────────────────

func newEnvSnapSmokeServer(cfgRepo *smokeConfigRepo, snapRepo *smokeSnapRepo) *httptest.Server {
	mergeResRepo := newSmokeMergeResRepo()
	hasher := postgres.SHA256Hasher{}
	clk := smokeFixClk{t: smokeEpoch040}

	mux := http.NewServeMux()
	envsethttp.NewEnvSnapHandlers(cfgRepo, snapRepo, hasher, clk).Register(mux)
	envsethttp.NewEnvStatusHandlers(cfgRepo, snapRepo).Register(mux)
	envsethttp.NewEnvMergeHandlers(cfgRepo, snapRepo, mergeResRepo, hasher, clk).Register(mux)
	envsethttp.NewEnvBaselineHandlers(cfgRepo, snapRepo, clk).Register(mux)
	return httptest.NewServer(mux)
}

func envPost(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func decodeBody(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return m
}

func assertCode(t *testing.T, label string, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		resp.Body.Close()
		t.Errorf("%s: want %d, got %d", label, want, resp.StatusCode)
	}
}
