package envsnap_test

import (
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

var epoch = time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

var clk = fixedClock{t: epoch}

const validHash = "a948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20"

// ── IsSensitiveKey ─────────────────────────────────────────────────────────────

func TestIsSensitiveKey(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"DATABASE_URL", true},
		{"DB_PASSWORD", true},
		{"SECRET_KEY", true},
		{"API_TOKEN", true},
		{"AUTH_CREDENTIAL", true},
		{"sec_value", true},
		{"PRIVATE_KEY", true},
		{"PEM_CERT", true},
		{"DSN_CONN", true},
		{"APP_PORT", false},
		{"HOST", false},
		{"DEBUG", false},
		{"PATH", false},
		{"GOPATH", false},
		{"JAVA_HOME", false},
	}
	for _, tc := range tests {
		got := envsnap.IsSensitiveKey(tc.key)
		if got != tc.want {
			t.Errorf("IsSensitiveKey(%q) = %v, want %v", tc.key, got, tc.want)
		}
	}
}

// ── EnvKey validation ─────────────────────────────────────────────────────────

func TestEnvKey_Validate(t *testing.T) {
	valid := []string{"APP_PORT", "DB_HOST", "_INTERNAL", "PATH", "A"}
	for _, k := range valid {
		if err := envsnap.EnvKey(k).Validate(); err != nil {
			t.Errorf("EnvKey(%q).Validate() unexpected error: %v", k, err)
		}
	}
	invalid := []string{"", "lowercase", "123START", "HAS-DASH", "HAS SPACE"}
	for _, k := range invalid {
		if err := envsnap.EnvKey(k).Validate(); err == nil {
			t.Errorf("EnvKey(%q).Validate() expected error, got nil", k)
		}
	}
}

// ── EnvEntry immutability ─────────────────────────────────────────────────────

func TestEnvEntry_Masked(t *testing.T) {
	e, _ := envsnap.NewEnvEntry("DB_PASSWORD", "secret123", true)
	if e.Masked() != "***" {
		t.Errorf("sensitive entry should be masked, got %q", e.Masked())
	}
	e2, _ := envsnap.NewEnvEntry("APP_PORT", "8080", false)
	if e2.Masked() != "8080" {
		t.Errorf("non-sensitive entry should not be masked, got %q", e2.Masked())
	}
}

// ── EnvSnapshot immutability ──────────────────────────────────────────────────

func TestEnvSnapshot_NoSetters(t *testing.T) {
	h := envsnap.SnapshotHash(validHash)
	id := envsnap.EnvConfigID("12345678-1234-4234-89ab-123456789abc")
	entries := []envsnap.EnvEntry{}

	snap, err := envsnap.NewEnvSnapshot(h, id, entries, clk)
	if err != nil {
		t.Fatalf("NewEnvSnapshot: %v", err)
	}
	// Entries() returns a copy — mutating it must not affect internal state
	got := snap.Entries()
	e, _ := envsnap.NewEnvEntry("INJECT", "evil", false)
	got = append(got, e)
	if snap.EntryCount() != 0 {
		t.Error("mutating Entries() result must not affect snapshot internal state")
	}
	_ = got
}

func TestEnvSnapshot_Validation(t *testing.T) {
	id := envsnap.EnvConfigID("12345678-1234-4234-89ab-123456789abc")

	if _, err := envsnap.NewEnvSnapshot("badhash", id, nil, clk); err == nil {
		t.Error("bad hash must be rejected")
	}
	if _, err := envsnap.NewEnvSnapshot(envsnap.SnapshotHash(validHash), "", nil, clk); err == nil {
		t.Error("empty configID must be rejected")
	}

	// Too many entries
	entries := make([]envsnap.EnvEntry, 0, 1001)
	for i := 0; i < 1001; i++ {
		key := envsnap.EnvKey("A")
		if i < 26 {
			key = envsnap.EnvKey(string(rune('A' + i)))
		} else {
			key = envsnap.EnvKey("A_" + string(rune('A'+i%26)))
		}
		e, _ := envsnap.NewEnvEntry(key, "v", false)
		entries = append(entries, e)
	}
	if _, err := envsnap.NewEnvSnapshot(envsnap.SnapshotHash(validHash), id, entries, clk); err == nil {
		t.Error("1001 entries must be rejected")
	}
}

// ── EnvConfig state machine ───────────────────────────────────────────────────

func TestEnvConfig_SoftDelete_Idempotent(t *testing.T) {
	id := envsnap.EnvConfigID("12345678-1234-4234-89ab-123456789abc")
	cfg, err := envsnap.NewEnvConfig(id, "ws-1", "my-env", clk)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IsDeleted() {
		t.Fatal("newly created config must not be deleted")
	}
	if err := cfg.SoftDelete(clk); err != nil {
		t.Fatalf("first SoftDelete: %v", err)
	}
	if !cfg.IsDeleted() {
		t.Error("config must be deleted after SoftDelete")
	}
	if err := cfg.SoftDelete(clk); err == nil {
		t.Error("second SoftDelete must return ErrConfigAlreadyDeleted")
	}
}

func TestEnvConfig_SetBaseline_DeletedConfig(t *testing.T) {
	id := envsnap.EnvConfigID("12345678-1234-4234-89ab-123456789abc")
	cfg, _ := envsnap.NewEnvConfig(id, "ws-1", "my-env", clk)
	_ = cfg.SoftDelete(clk)
	h := envsnap.SnapshotHash(validHash)
	if err := cfg.SetBaseline(h, clk); err == nil {
		t.Error("SetBaseline on deleted config must return error")
	}
}

func TestEnvConfig_InvalidName(t *testing.T) {
	id := envsnap.EnvConfigID("12345678-1234-4234-89ab-123456789abc")
	invalid := []string{"", "../../etc/passwd", "has/slash", "has\\backslash"}
	for _, name := range invalid {
		if _, err := envsnap.NewEnvConfig(id, "ws-1", name, clk); err == nil {
			t.Errorf("name %q must be rejected", name)
		}
	}
}

// ── Merge ─────────────────────────────────────────────────────────────────────

func makeEntry(t *testing.T, key, val string) envsnap.EnvEntry {
	t.Helper()
	e, err := envsnap.NewEnvEntry(envsnap.EnvKey(key), val, envsnap.IsSensitiveKey(key))
	if err != nil {
		t.Fatalf("NewEnvEntry(%q): %v", key, err)
	}
	return e
}

func TestMerge_Overwrite(t *testing.T) {
	base := []envsnap.EnvEntry{makeEntry(t, "PORT", "5432"), makeEntry(t, "HOST", "localhost")}
	source := []envsnap.EnvEntry{makeEntry(t, "PORT", "5433"), makeEntry(t, "DEBUG", "true")}

	merged, _, err := envsnap.MergeEntries(base, source, envsnap.MergeStrategyOverwrite, nil)
	if err != nil {
		t.Fatalf("MergeEntries: %v", err)
	}
	m := make(map[string]string)
	for _, e := range merged {
		m[string(e.Key())] = e.Value()
	}
	if m["PORT"] != "5433" {
		t.Errorf("overwrite: PORT should be 5433, got %q", m["PORT"])
	}
	if m["DEBUG"] != "true" {
		t.Errorf("overwrite: DEBUG should be added")
	}
	if m["HOST"] != "localhost" {
		t.Errorf("overwrite: HOST should be preserved")
	}
}

func TestMerge_Additive_TargetPreserved(t *testing.T) {
	base := []envsnap.EnvEntry{makeEntry(t, "PORT", "5432")}
	source := []envsnap.EnvEntry{makeEntry(t, "PORT", "5433"), makeEntry(t, "DEBUG", "true")}

	merged, _, err := envsnap.MergeEntries(base, source, envsnap.MergeStrategyAdditive, nil)
	if err != nil {
		t.Fatalf("MergeEntries: %v", err)
	}
	m := make(map[string]string)
	for _, e := range merged {
		m[string(e.Key())] = e.Value()
	}
	if m["PORT"] != "5432" {
		t.Errorf("additive: PORT must stay 5432 (target value), got %q", m["PORT"])
	}
	if m["DEBUG"] != "true" {
		t.Error("additive: DEBUG must be added from source")
	}
}

func TestMerge_Selective_UnresolvedConflict(t *testing.T) {
	base := []envsnap.EnvEntry{makeEntry(t, "PORT", "5432")}
	source := []envsnap.EnvEntry{makeEntry(t, "PORT", "5433")}

	_, _, err := envsnap.MergeEntries(base, source, envsnap.MergeStrategySelective, nil)
	if err == nil {
		t.Error("selective without resolutions for conflict must return ErrUnresolvedConflict")
	}
}

func TestMerge_Selective_WithResolution(t *testing.T) {
	base := []envsnap.EnvEntry{makeEntry(t, "PORT", "5432")}
	source := []envsnap.EnvEntry{makeEntry(t, "PORT", "5433")}
	resolutions := map[envsnap.EnvKey]string{"PORT": "source"}

	merged, applied, err := envsnap.MergeEntries(base, source, envsnap.MergeStrategySelective, resolutions)
	if err != nil {
		t.Fatalf("MergeEntries: %v", err)
	}
	if merged[0].Value() != "5433" {
		t.Errorf("selective with source resolution: want 5433, got %q", merged[0].Value())
	}
	if applied["PORT"] != "source" {
		t.Error("applied map must record the resolution used")
	}
}

// ── DetectDrift ───────────────────────────────────────────────────────────────

func TestDetectDrift_SameHash_NoWalk(t *testing.T) {
	h := envsnap.SnapshotHash(validHash)
	// Both baseline and current use the same hash — drift should short-circuit
	report := envsnap.DetectDrift(h, h,
		[]envsnap.EnvEntry{makeEntry(t, "PORT", "5432")},
		[]envsnap.EnvEntry{makeEntry(t, "PORT", "9999")}, // different content but same hash
	)
	if report.HasDrift() {
		t.Error("identical hashes must not produce drift (short-circuit)")
	}
}

func TestDetectDrift_SymmetricDiff(t *testing.T) {
	h1 := envsnap.SnapshotHash(validHash)
	h2 := envsnap.SnapshotHash("b948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")

	baseline := []envsnap.EnvEntry{
		makeEntry(t, "APP_HOST", "localhost"),
		makeEntry(t, "APP_PORT", "5432"),
		makeEntry(t, "OLD_KEY", "gone"),
	}
	current := []envsnap.EnvEntry{
		makeEntry(t, "APP_HOST", "prod.server"),
		makeEntry(t, "APP_PORT", "5432"),
		makeEntry(t, "NEW_KEY", "added"),
	}

	report := envsnap.DetectDrift(h1, h2, baseline, current)

	if len(report.Removed) != 1 || report.Removed[0].Key != "OLD_KEY" {
		t.Error("OLD_KEY must be in Removed")
	}
	if len(report.Added) != 1 || report.Added[0].Key != "NEW_KEY" {
		t.Error("NEW_KEY must be in Added")
	}
	if len(report.Changed) != 1 || report.Changed[0].Key != "APP_HOST" {
		t.Error("APP_HOST must be in Changed")
	}
}

func TestDetectDrift_SensitiveValuesMasked(t *testing.T) {
	h1 := envsnap.SnapshotHash(validHash)
	h2 := envsnap.SnapshotHash("c948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")

	baseline := []envsnap.EnvEntry{makeEntry(t, "DB_PASSWORD", "old_secret")}
	current := []envsnap.EnvEntry{makeEntry(t, "DB_PASSWORD", "new_secret")}

	report := envsnap.DetectDrift(h1, h2, baseline, current)
	if len(report.Changed) != 1 {
		t.Fatal("DB_PASSWORD must be in Changed")
	}
	if report.Changed[0].BaselineValue != "***" || report.Changed[0].CurrentValue != "***" {
		t.Error("sensitive values must be masked in drift report")
	}
}

func TestDetectDrift_SortedByKey(t *testing.T) {
	h1 := envsnap.SnapshotHash(validHash)
	h2 := envsnap.SnapshotHash("d948904f2f0f479b8f936f443923ebf75f9d18d9bbd9ee1eae50d5e0dab5ec20")

	current := []envsnap.EnvEntry{
		makeEntry(t, "Z_KEY", "z"),
		makeEntry(t, "A_KEY", "a"),
		makeEntry(t, "M_KEY", "m"),
	}
	report := envsnap.DetectDrift(h1, h2, nil, current)

	if len(report.Added) != 3 {
		t.Fatalf("expected 3 added, got %d", len(report.Added))
	}
	if report.Added[0].Key != "A_KEY" || report.Added[1].Key != "M_KEY" || report.Added[2].Key != "Z_KEY" {
		t.Error("drift entries must be sorted by key")
	}
}
