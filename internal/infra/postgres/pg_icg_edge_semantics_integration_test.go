//go:build integration

package postgres_test

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

// edgeSemFixtureSQL is synthetic: one service uses an SA, a secret, a VPC connector, a bucket, a config param and a KMS key.
const edgeSemFixtureSQL = `
INSERT INTO icg_entity_types (id, label)
 SELECT v, v FROM unnest(ARRAY['service', 'service_account', 'secret', 'vpc_connector', 'bucket', 'config_param', 'kms_key']) AS v
 WHERE $1 <> '' ON CONFLICT (id) DO NOTHING;
INSERT INTO icg_entities (id, workspace_id, type_id, env, name, metadata) VALUES
 ('dev:service:api', $1, 'service', 'dev', 'api', '{}'),
 ('dev:service_account:api-sa', $1, 'service_account', 'dev', 'api-sa', '{"email":"api-sa@example.test"}'),
 ('dev:secret:db-pass', $1, 'secret', 'dev', 'db-pass', '{}'),
 ('dev:vpc_connector:conn', $1, 'vpc_connector', 'dev', 'conn', '{}'),
 ('dev:bucket:assets', $1, 'bucket', 'dev', 'assets', '{}'),
 ('dev:config_param:flags', $1, 'config_param', 'dev', 'flags', '{}'),
 ('dev:kms_key:key', $1, 'kms_key', 'dev', 'key', '{}');
INSERT INTO icg_edges (id, workspace_id, from_id, to_id, relation_type) VALUES
 ('e-sa', $1, 'dev:service:api', 'dev:service_account:api-sa', 'uses'),
 ('e-secret', $1, 'dev:service:api', 'dev:secret:db-pass', 'uses'),
 ('e-conn', $1, 'dev:service:api', 'dev:vpc_connector:conn', 'uses'),
 ('e-bucket', $1, 'dev:service:api', 'dev:bucket:assets', 'uses'),
 ('e-param', $1, 'dev:service:api', 'dev:config_param:flags', 'uses'),
 ('e-kms', $1, 'dev:service:api', 'dev:kms_key:key', 'uses'),
 ('e-dep', $1, 'dev:service:api', 'dev:secret:db-pass', 'depends-on');
INSERT INTO deploy_manifests (workspace_id, service, env, payload, updated_at) VALUES
 ($1, 'api', 'dev', '{"IAM":[{"Member":"serviceAccount:api-sa@example.test","Role":"roles/run.invoker"},{"Member":"user:someone@example.test","Role":"roles/viewer"}]}', now()),
 ($1, 'batch', 'dev', '{"IAM":null}', now())
`

// TestICGEdgeSemanticsFixture proves the semantic of each edge kind and the grants of a manifest, on synthetic rows.
func TestICGEdgeSemanticsFixture(t *testing.T) {
	base := os.Getenv(confTestDSNEnv)
	if base == "" {
		t.Skipf("set %s to run the edge semantics test", confTestDSNEnv)
	}
	pool := localDBBoot(t, base)
	ctx := context.Background()
	const ws = "SEM-FIXTURE"
	for _, stmt := range strings.Split(edgeSemFixtureSQL, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := pool.Exec(ctx, stmt, ws); err != nil {
			t.Fatalf("seed: %v\n%s", err, stmt)
		}
	}
	got := tboxRows(t, pool, `SELECT edge_id, semantic FROM icg_edge_semantics WHERE workspace_id = $1`, ws)
	want := map[string]string{"e-sa": "runs_as", "e-secret": "reads_secret", "e-conn": "connects_via", "e-bucket": "accesses_data"}
	tboxAssertEqual(t, "icg_edge_semantics", want, got)

	var edges int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM icg_edges WHERE workspace_id = $1`, ws).Scan(&edges); err != nil || edges != 7 {
		t.Fatalf("the view must not change the edges: count %d, err %v", edges, err)
	}

	grants := tboxRows(t, pool, `SELECT member_name, member_kind || '|' || coalesce(identity_entity_id, '-') || '|' ||
		coalesce(resource_entity_id, '-') || '|' || scope || '|' || role FROM icg_identity_grants WHERE workspace_id = $1`, ws)
	tboxAssertEqual(t, "icg_identity_grants", map[string]string{
		"api-sa@example.test":  "serviceAccount|dev:service_account:api-sa|dev:service:api|service|roles/run.invoker",
		"someone@example.test": "user|-|dev:service:api|service|roles/viewer",
	}, grants)
}

// TestICGEdgeSemanticsViewEqualsGo proves on a copy of the live ICG tables that the view equals TBox.EdgeSemantic.
// It logs counts only, never names.
func TestICGEdgeSemanticsViewEqualsGo(t *testing.T) {
	base, source := os.Getenv(confTestDSNEnv), os.Getenv(icgCompatSourceEnv)
	if base == "" || source == "" {
		t.Skipf("set %s and %s to run the live view check", confTestDSNEnv, icgCompatSourceEnv)
	}
	pool := icgCompatBootCopy(t, base, source)
	tb := (&icgapp.Service{}).TBox()

	want := map[string]string{}
	for key, pair := range edgeTargets(t, pool) {
		if sem := tb.EdgeSemantic(pair[0], pair[1]); sem != "" {
			want[key] = sem
		}
	}
	got := tboxRows(t, pool, `SELECT workspace_id || '/' || edge_id, semantic FROM icg_edge_semantics`)
	tboxAssertEqual(t, "icg_edge_semantics (live copy)", want, got)

	counts := map[string]int{}
	for _, sem := range got {
		counts[sem]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("semantic %s: %d edges", k, counts[k])
	}
}

// edgeTargets gives each edge key with its relation type and target type.
func edgeTargets(t *testing.T, pool *pgxpool.Pool) map[string][2]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT e.workspace_id || '/' || e.id, e.relation_type, t.type_id
		FROM icg_edges e JOIN icg_entities t ON t.workspace_id = e.workspace_id AND t.id = e.to_id`)
	if err != nil {
		t.Fatalf("edge targets: %v", err)
	}
	defer rows.Close()
	out := map[string][2]string{}
	for rows.Next() {
		var key, rel, typeID string
		if err := rows.Scan(&key, &rel, &typeID); err != nil {
			t.Fatalf("scan edge target: %v", err)
		}
		out[key] = [2]string{rel, typeID}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("edge targets rows: %v", err)
	}
	return out
}
