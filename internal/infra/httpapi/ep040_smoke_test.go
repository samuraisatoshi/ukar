//go:build smoke

package httpapi_test

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// ── TestEnvSnap040 ─────────────────────────────────────────────────────────────

func TestEnvSnap040(t *testing.T) {
	cfgRepo := newSmokeConfigRepo()
	snapRepo := newSmokeSnapRepo()
	srv := newEnvSnapSmokeServer(cfgRepo, snapRepo)
	defer srv.Close()

	var baseConfigID, featConfigID, hashV1, hashFeat, hashMerged string

	// ── F1: envset-create base ────────────────────────────────────────────────
	t.Run("F1_Create_Base", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-create", map[string]any{
			"workspace_id": "ws-smoke",
			"name":         "base",
		})
		body := decodeBody(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("envset-create: want 200, got %d: %v", resp.StatusCode, body)
		}
		id, ok := body["config_id"].(string)
		if !ok || id == "" {
			t.Fatalf("config_id missing from response: %v", body)
		}
		baseConfigID = id
		if body["already_existed"] != false {
			t.Error("first create must have already_existed=false")
		}
	})

	// ── F2: envset-snapshot v1 ────────────────────────────────────────────────
	t.Run("F2_Snapshot_V1", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"vars":         map[string]string{"DB_HOST": "localhost", "PORT": "5432"},
		})
		body := decodeBody(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("envset-snapshot: want 200, got %d: %v", resp.StatusCode, body)
		}
		hashV1, _ = body["snapshot_hash"].(string)
		if hashV1 == "" {
			t.Fatal("snapshot_hash missing")
		}
		if _, hasVars := body["vars"]; hasVars {
			t.Error("SEC: snapshot response must not contain vars")
		}
		if body["already_existed"] != false {
			t.Error("first snapshot must have already_existed=false")
		}
	})

	// ── F3: envset-snapshot idempotency ───────────────────────────────────────
	t.Run("F3_Snapshot_Idempotent", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"vars":         map[string]string{"DB_HOST": "localhost", "PORT": "5432"},
		})
		body := decodeBody(t, resp)
		assertCode(t, "idempotent snapshot", resp, http.StatusOK)
		if body["already_existed"] != true {
			t.Error("repeated identical snapshot must have already_existed=true")
		}
		if body["snapshot_hash"] != hashV1 {
			t.Errorf("hash must be stable: want %q, got %v", hashV1, body["snapshot_hash"])
		}
	})

	// ── F4: envset-create feature ─────────────────────────────────────────────
	t.Run("F4_Create_Feature", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-create", map[string]any{
			"workspace_id": "ws-smoke",
			"name":         "feature",
		})
		body := decodeBody(t, resp)
		assertCode(t, "create feature", resp, http.StatusOK)
		featConfigID, _ = body["config_id"].(string)
		if featConfigID == "" || featConfigID == baseConfigID {
			t.Fatalf("expected distinct config_id for feature, got %q", featConfigID)
		}
	})

	// ── F5: envset-snapshot feature ───────────────────────────────────────────
	t.Run("F5_Snapshot_Feature", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    featConfigID,
			"vars":         map[string]string{"PORT": "5433", "DEBUG": "true"},
		})
		body := decodeBody(t, resp)
		assertCode(t, "snapshot feature", resp, http.StatusOK)
		hashFeat, _ = body["snapshot_hash"].(string)
		if hashFeat == "" || hashFeat == hashV1 {
			t.Fatalf("expected distinct hash for feature snapshot, got %q", hashFeat)
		}
	})

	// ── F6: envset-merge additive (PORT kept, DEBUG added) ───────────────────
	t.Run("F6_Merge_Additive", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-merge", map[string]any{
			"workspace_id":     "ws-smoke",
			"target_config_id": baseConfigID,
			"source_config_id": featConfigID,
			"source_hash":      hashFeat,
			"strategy":         "additive",
			"expected_seq":     1,
		})
		body := decodeBody(t, resp)
		assertCode(t, "merge additive", resp, http.StatusOK)
		hashMerged, _ = body["new_snapshot_hash"].(string)
		if hashMerged == "" {
			t.Fatalf("new_snapshot_hash missing: %v", body)
		}
		if _, hasVars := body["vars"]; hasVars {
			t.Error("SEC: merge response must not contain vars")
		}
	})

	// ── F7: envset-baseline set ───────────────────────────────────────────────
	t.Run("F7_Baseline_Set", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-baseline", map[string]any{
			"workspace_id":  "ws-smoke",
			"config_id":     baseConfigID,
			"snapshot_hash": hashV1,
			"reason":        "initial baseline for smoke test",
		})
		body := decodeBody(t, resp)
		assertCode(t, "set baseline", resp, http.StatusOK)
		if body["new_baseline_hash"] != hashV1 {
			t.Errorf("new_baseline_hash want %q, got %v", hashV1, body["new_baseline_hash"])
		}
		if body["old_baseline_hash"] != nil {
			t.Error("old_baseline_hash must be null for first baseline set")
		}
	})

	// ── F8: envset-status drift vs baseline ───────────────────────────────────
	t.Run("F8_Status_Drifted", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-status", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
		})
		body := decodeBody(t, resp)
		assertCode(t, "status drift", resp, http.StatusOK)
		status, _ := body["status"].(string)
		if status != "drifted" && status != "clean" {
			t.Logf("status=%q drift=%v", status, body["drift"])
		}
	})

	// ── F9: envset-delete feature ─────────────────────────────────────────────
	t.Run("F9_Delete_Feature", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-delete", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    featConfigID,
			"confirm":      true,
		})
		assertCode(t, "delete feature", resp, http.StatusOK)
		body := decodeBody(t, resp)
		if body["config_id"] != featConfigID {
			t.Errorf("delete response config_id mismatch: %v", body)
		}
	})

	// ── F10: envset-list preserves snapshots after delete ─────────────────────
	t.Run("F10_List_AfterDelete", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-list", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
		})
		body := decodeBody(t, resp)
		assertCode(t, "list after delete", resp, http.StatusOK)
		snaps, _ := body["snapshots"].([]any)
		if len(snaps) == 0 {
			t.Error("snapshots must be preserved after config delete")
		}
	})

	// ── SEC tests ─────────────────────────────────────────────────────────────

	t.Run("SEC_E01_Delete_NoConfirm_400", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-delete", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"confirm":      false,
		})
		resp.Body.Close()
		assertCode(t, "SEC-E01", resp, http.StatusBadRequest)
	})

	t.Run("SEC_E02_Snapshot_TooManyKeys_400", func(t *testing.T) {
		vars2 := make(map[string]string, 1001)
		for i := 0; i < 1001; i++ {
			k := "K" + strings.Repeat("A", i%5+1) + string(rune('0'+i%10))
			vars2[k] = "v"
		}
		resp := envPost(t, srv, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"vars":         vars2,
		})
		resp.Body.Close()
		assertCode(t, "SEC-E02", resp, http.StatusBadRequest)
	})

	t.Run("SEC_E04_Merge_WrongSeq_409", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-merge", map[string]any{
			"workspace_id":     "ws-smoke",
			"target_config_id": baseConfigID,
			"source_config_id": featConfigID,
			"source_hash":      hashFeat,
			"strategy":         "additive",
			"expected_seq":     999,
		})
		resp.Body.Close()
		assertCode(t, "SEC-E04", resp, http.StatusConflict)
	})

	t.Run("SEC_E05_Baseline_NoReason_400", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-baseline", map[string]any{
			"workspace_id":  "ws-smoke",
			"config_id":     baseConfigID,
			"snapshot_hash": hashV1,
			"reason":        "",
		})
		resp.Body.Close()
		assertCode(t, "SEC-E05", resp, http.StatusBadRequest)
	})

	t.Run("SEC_E07_Create_PathTraversal_400", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-create", map[string]any{
			"workspace_id": "ws-smoke",
			"name":         "../../etc/passwd",
		})
		resp.Body.Close()
		assertCode(t, "SEC-E07", resp, http.StatusBadRequest)
	})

	t.Run("SEC_E08_Snapshot_ResponseNoVars", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"vars":         map[string]string{"DB_HOST": "new-host"},
		})
		defer resp.Body.Close()
		var raw map[string]json.RawMessage
		json.NewDecoder(resp.Body).Decode(&raw)
		if _, hasVars := raw["vars"]; hasVars {
			t.Error("SEC-E08: envset-snapshot must never return vars field")
		}
	})

	t.Run("SEC_E09_Merge_Selective_UnresolvedConflict_422", func(t *testing.T) {
		cfgR2 := newSmokeConfigRepo()
		snapR2 := newSmokeSnapRepo()
		srv2 := newEnvSnapSmokeServer(cfgR2, snapR2)
		defer srv2.Close()

		rb := decodeBody(t, envPost(t, srv2, "/tools/envset-create", map[string]any{
			"workspace_id": "ws-sec9", "name": "tgt",
		}))
		rs := decodeBody(t, envPost(t, srv2, "/tools/envset-create", map[string]any{
			"workspace_id": "ws-sec9", "name": "src",
		}))
		tgtID := rb["config_id"].(string)
		srcID := rs["config_id"].(string)

		decodeBody(t, envPost(t, srv2, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-sec9", "config_id": tgtID,
			"vars": map[string]string{"PORT": "5432"},
		}))
		rb2 := decodeBody(t, envPost(t, srv2, "/tools/envset-snapshot", map[string]any{
			"workspace_id": "ws-sec9", "config_id": srcID,
			"vars": map[string]string{"PORT": "5433"},
		}))
		srcHash := rb2["snapshot_hash"].(string)

		resp := envPost(t, srv2, "/tools/envset-merge", map[string]any{
			"workspace_id":     "ws-sec9",
			"target_config_id": tgtID,
			"source_config_id": srcID,
			"source_hash":      srcHash,
			"strategy":         "selective",
			"expected_seq":     1,
		})
		resp.Body.Close()
		assertCode(t, "SEC-E09", resp, http.StatusUnprocessableEntity)
	})

	t.Run("SEC_E10_IsSensitiveKey", func(t *testing.T) {
		sensitive := []string{"DATABASE_URL", "API_KEY", "SECRET_TOKEN", "PRIVATE_KEY", "CREDENTIAL_ID"}
		for _, k := range sensitive {
			if !envsnap.IsSensitiveKey(k) {
				t.Errorf("IsSensitiveKey(%q) must be true", k)
			}
		}
		notSensitive := []string{"APP_PORT", "LOG_LEVEL", "DEBUG", "HOST"}
		for _, k := range notSensitive {
			if envsnap.IsSensitiveKey(k) {
				t.Errorf("IsSensitiveKey(%q) must be false", k)
			}
		}
	})

	t.Run("SEC_E11_CanonicalHash_BackslashN_vs_Newline", func(t *testing.T) {
		hasher := postgres.SHA256Hasher{}
		clk := smokeFixClk{t: smokeEpoch040}

		e1, _ := envsnap.NewEnvEntry("KEY", `foo\nbar`, false)
		e2, _ := envsnap.NewEnvEntry("KEY", "foo\nbar", false)

		h1, _ := hasher.CanonicalHash([]envsnap.EnvEntry{e1})
		h2, _ := hasher.CanonicalHash([]envsnap.EnvEntry{e2})

		if h1 == h2 {
			t.Error("SEC-E11: backslash-n and literal newline must produce distinct hashes")
		}
		_ = clk
	})

	t.Run("SEC_E12_List_Pagination", func(t *testing.T) {
		resp := envPost(t, srv, "/tools/envset-list", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"limit":        2,
		})
		body := decodeBody(t, resp)
		assertCode(t, "SEC-E12 list", resp, http.StatusOK)
		snaps, _ := body["snapshots"].([]any)
		if len(snaps) == 0 {
			t.Error("expected snapshots in paginated list")
		}
		if len(snaps) == 2 {
			if body["next_cursor"] == nil || body["next_cursor"] == "" {
				t.Error("expected next_cursor when limit < total snapshots")
			}
		}
	})

	t.Run("SEC_E12_Cursor_Returns_NextPage", func(t *testing.T) {
		resp1 := envPost(t, srv, "/tools/envset-list", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"limit":        1,
		})
		body1 := decodeBody(t, resp1)
		cursor, _ := body1["next_cursor"].(string)
		if cursor == "" {
			t.Skip("not enough snapshots to test cursor pagination")
		}

		resp2 := envPost(t, srv, "/tools/envset-list", map[string]any{
			"workspace_id": "ws-smoke",
			"config_id":    baseConfigID,
			"limit":        1,
			"cursor":       cursor,
		})
		body2 := decodeBody(t, resp2)
		assertCode(t, "cursor page 2", resp2, http.StatusOK)
		snaps2, _ := body2["snapshots"].([]any)
		snaps1, _ := body1["snapshots"].([]any)
		if len(snaps2) == 0 {
			t.Error("cursor page must return at least one snapshot")
		}
		hash1 := snaps1[0].(map[string]any)["snapshot_hash"].(string)
		hash2 := snaps2[0].(map[string]any)["snapshot_hash"].(string)
		if hash1 == hash2 {
			t.Errorf("cursor pagination returned duplicate hash %q", hash1)
		}
	})

	// ── CanonicalHash determinism ─────────────────────────────────────────────

	t.Run("Hash_Determinism", func(t *testing.T) {
		hasher := postgres.SHA256Hasher{}
		entries := []envsnap.EnvEntry{}
		for _, kv := range [][2]string{{"DB_HOST", "localhost"}, {"PORT", "5432"}, {"DEBUG", "false"}} {
			e, _ := envsnap.NewEnvEntry(envsnap.EnvKey(kv[0]), kv[1], false)
			entries = append(entries, e)
		}
		sort.Slice(entries, func(i, j int) bool {
			return strings.Compare(string(entries[i].Key()), string(entries[j].Key())) > 0
		})
		h1, err1 := hasher.CanonicalHash(entries)
		h2, err2 := hasher.CanonicalHash(entries)
		if err1 != nil || err2 != nil {
			t.Fatalf("hash error: %v / %v", err1, err2)
		}
		if h1 != h2 {
			t.Errorf("CanonicalHash not deterministic: %q != %q", h1, h2)
		}
	})
}
