//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/app/icg/icgcompat"
)

// icgCompatPortable are the files that the differential copies into the base worktree.
// The capture code uses only the public ICG API, so it compiles at an older revision too.
var icgCompatPortable = []string{
	"internal/app/icg/icgcompat/compare.go",
	"internal/app/icg/icgcompat/capture.go",
	"internal/infra/postgres/pg_icg_compat_support_integration_test.go",
	"internal/infra/postgres/pg_icg_compat_integration_test.go",
	"internal/infra/postgres/pg_local_db_integration_test.go",
}

const icgCompatFixtureWS = "COMPAT-FIXTURE"

// icgCompatFixtureSQL is synthetic: dev passes every policy, prod breaks several.
const icgCompatFixtureSQL = `
INSERT INTO icg_env_workspace (env, workspace_id) VALUES ('dev', $1), ('prod', $1) ON CONFLICT DO NOTHING;
INSERT INTO icg_entities (id, workspace_id, type_id, env, name, metadata) VALUES
 ('dev:service:orders-api', $1, 'service', 'dev', 'orders-api', '{"service_account":"orders-api-sa","vpc_connector":"conn-a"}'),
 ('dev:service_account:orders-api-sa', $1, 'service_account', 'dev', 'orders-api-sa', '{"role":"roles/run.invoker"}'),
 ('dev:secret:orders-db-password', $1, 'secret', 'dev', 'orders-db-password', '{}'),
 ('prod:service:orders-api', $1, 'service', 'prod', 'orders-api', '{}'),
 ('prod:service:worker', $1, 'service', 'prod', 'worker', '{"service_account":"worker-sa","vpc_connector":"conn-b"}'),
 ('prod:service_account:broad-sa', $1, 'service_account', 'prod', 'broad-sa', '{"role":"roles/editor"}'),
 ('prod:redis:cache', $1, 'redis', 'prod', 'cache', '{}'),
 ('prod:load_balancer:edge-lb', $1, 'load_balancer', 'prod', 'edge-lb', '{}'),
 ('prod:bucket:assets', $1, 'bucket', 'prod', 'assets', '{"project":"example-prod"}');
INSERT INTO icg_edges (id, workspace_id, from_id, to_id, relation_type) VALUES
 ('e-dev-api-sa', $1, 'dev:service:orders-api', 'dev:service_account:orders-api-sa', 'uses'),
 ('e-dev-api-secret', $1, 'dev:service:orders-api', 'dev:secret:orders-db-password', 'uses'),
 ('e-prod-worker-cache', $1, 'prod:service:worker', 'prod:redis:cache', 'uses');
UPDATE icg_edges SET metadata = '{"port":6379}' WHERE id = 'e-prod-worker-cache' AND workspace_id = $1;
INSERT INTO icg_entities (id, workspace_id, type_id, env, name, metadata) VALUES
 ('prod:project:example-prod', $1, 'project', 'prod', 'example-prod', '{}');
UPDATE icg_entities SET parent_id = 'prod:project:example-prod' WHERE id = 'prod:service:orders-api' AND workspace_id = $1;
INSERT INTO icg_gates (workspace_id, env, status) VALUES ($1, 'dev', 'open'), ($1, 'prod', 'open');
UPDATE icg_entity_types SET metadata_schema = '{"type":"object","required":["owner"],"properties":{"owner":{"type":"string"}}}' WHERE id = 'secret' AND $1 <> '';
`

// TestICGCompatFixtureGolden runs the capture on the synthetic fixture and compares it with the committed golden file.
// Set UKAR_ICG_COMPAT_UPDATE_GOLDEN=1 only on the card that creates the golden file.
func TestICGCompatFixtureGolden(t *testing.T) {
	base := os.Getenv(confTestDSNEnv)
	if base == "" {
		t.Skipf("set %s to run the ICG compatibility fixture", confTestDSNEnv)
	}
	golden, err := filepath.Abs(filepath.Join("testdata", "icg_compat_golden.json"))
	if err != nil {
		t.Fatalf("golden path: %v", err)
	}
	pool := localDBBoot(t, base)
	icgCompatSeedFixture(t, pool)
	got := icgCompatCapture(t, pool)
	icgCompatAssertFixtureCoverage(t, got)

	if os.Getenv(icgCompatUpdateEnv) == "1" {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		t.Logf("golden written: %s", golden)
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	icgCompatFailOnDiff(t, want, got)
}

// TestICGCompatCapture writes the capture of a copy of the source ICG data to a file outside the repository.
// The differential runs it at the base revision.
func TestICGCompatCapture(t *testing.T) {
	base, source, out := os.Getenv(confTestDSNEnv), os.Getenv(icgCompatSourceEnv), os.Getenv(icgCompatOutEnv)
	if base == "" || source == "" || out == "" {
		t.Skipf("set %s, %s and %s to capture a copy of real ICG data", confTestDSNEnv, icgCompatSourceEnv, icgCompatOutEnv)
	}
	outPath := icgCompatOutsideRepo(t, icgCompatRepoRoot(t), out)
	pool := icgCompatBootCopy(t, base, source)
	if err := os.WriteFile(outPath, icgCompatCapture(t, pool), 0o600); err != nil {
		t.Fatalf("write capture: %v", err)
	}
}

// TestICGCompatDifferential captures a copy of the source data at the base revision and at this revision, and compares them.
func TestICGCompatDifferential(t *testing.T) {
	base, source, rev := os.Getenv(confTestDSNEnv), os.Getenv(icgCompatSourceEnv), os.Getenv(icgCompatBaseRevEnv)
	if base == "" || source == "" || rev == "" {
		t.Skipf("set %s, %s and %s to run the ICG differential", confTestDSNEnv, icgCompatSourceEnv, icgCompatBaseRevEnv)
	}
	root := icgCompatRepoRoot(t)
	var keep string
	if out := os.Getenv(icgCompatOutEnv); out != "" {
		keep = icgCompatOutsideRepo(t, root, out)
	}
	dir := t.TempDir()
	baseOut := filepath.Join(dir, "base.json")
	icgCompatRunBase(t, root, filepath.Join(dir, "base"), rev, baseOut)

	newOut := icgCompatCapture(t, icgCompatBootCopy(t, base, source))
	if keep != "" {
		if err := os.WriteFile(keep, newOut, 0o600); err != nil {
			t.Fatalf("write new capture: %v", err)
		}
	}
	oldDoc, err := os.ReadFile(baseOut)
	if err != nil {
		t.Fatalf("read base capture: %v", err)
	}
	icgCompatFailOnDiff(t, oldDoc, newOut)
}

// icgCompatRunBase makes a detached worktree at rev, adds the portable files, and runs the capture there.
func icgCompatRunBase(t *testing.T, root, wt, rev, out string) {
	t.Helper()
	icgCompatRun(t, root, nil, "git", "worktree", "add", "--detach", wt, rev)
	t.Cleanup(func() {
		cmd := exec.Command("git", "worktree", "remove", "--force", wt)
		cmd.Dir = root
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("remove base worktree %s: %v: %s", wt, err, b)
		}
	})
	for _, rel := range icgCompatPortable {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read portable file %s: %v", rel, err)
		}
		dst := filepath.Join(wt, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", rel, err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatalf("write portable file %s: %v", rel, err)
		}
	}
	icgCompatRun(t, wt, []string{icgCompatOutEnv + "=" + out}, "go", "test", "-tags", "integration", "-count=1",
		"-run", "^TestICGCompatCapture$", "./internal/infra/postgres/")
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("base capture %s is missing (did the base test skip?): %v", out, err)
	}
}

func icgCompatRun(t *testing.T, dir string, env []string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	b, err := cmd.CombinedOutput()
	if err != nil {
		const tail = 4000
		if len(b) > tail {
			b = b[len(b)-tail:]
		}
		t.Fatalf("%s %v in %s: %v\n%s", name, args, dir, err, b)
	}
}

func icgCompatFailOnDiff(t *testing.T, oldDoc, newDoc []byte) {
	t.Helper()
	diffs, err := icgcompat.Compare(oldDoc, newDoc)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	const show = 50
	for i, d := range diffs {
		if i == show {
			t.Errorf("... %d more diffs", len(diffs)-show)
			break
		}
		t.Errorf("contract break: %s", d)
	}
}

func icgCompatSeedFixture(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()
	for _, stmt := range strings.Split(icgCompatFixtureSQL, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := conn.Exec(ctx, stmt, icgCompatFixtureWS); err != nil {
			t.Fatalf("seed fixture: %v\n%s", err, stmt)
		}
	}
}

// icgCompatAssertFixtureCoverage proves that the fixture reaches both verdicts of the plan approval.
func icgCompatAssertFixtureCoverage(t *testing.T, doc []byte) {
	t.Helper()
	var parsed struct {
		Targets []struct {
			Env  string `json:"env"`
			Plan struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			} `json:"plan_approval"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(doc, &parsed); err != nil {
		t.Fatalf("parse capture: %v", err)
	}
	approved, refused := false, false
	for _, tg := range parsed.Targets {
		approved = approved || (tg.Plan.Status == "approved" && tg.Plan.Error == "")
		refused = refused || tg.Plan.Error != ""
	}
	if len(parsed.Targets) != 2 || !approved || !refused {
		t.Fatalf("fixture must give 2 targets, one approved plan and one refused plan; got %+v", parsed.Targets)
	}
	// The golden file must hold each omitempty field once, so that Compare knows the full key set.
	var generic any
	if err := json.Unmarshal(doc, &generic); err != nil {
		t.Fatalf("parse capture: %v", err)
	}
	keys := map[string]bool{}
	icgCompatKeyNames(generic, keys)
	for _, k := range []string{"parent_id", "metadata", "detail", "entity_id", "NotEvaluated", "Notice", "violations", "missing_checks", "error", "Integrity", "type_id"} {
		if !keys[k] {
			t.Errorf("fixture does not fill the optional field %q", k)
		}
	}
}

func icgCompatKeyNames(v any, keys map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			keys[k] = true
			icgCompatKeyNames(child, keys)
		}
	case []any:
		for _, child := range x {
			icgCompatKeyNames(child, keys)
		}
	}
}
