//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// resKeyFixtureSQL is synthetic. The two service accounts follow the two live id rules and must share one key.
const resKeyFixtureSQL = `
INSERT INTO icg_entity_types (id, label)
 SELECT v, v FROM unnest(ARRAY['project', 'service_account', 'bucket', 'firestore_database']) AS v
 WHERE $1 <> '' ON CONFLICT (id) DO NOTHING;
INSERT INTO icg_entities (id, workspace_id, type_id, env, name, metadata) VALUES
 ('qa:project:proj-1', $1, 'project', 'qa', 'proj-1', '{"project_id":"proj-1"}'),
 ('api-sa', $1, 'service_account', 'qa', 'api-sa', '{"email":"api-sa@proj-1.iam.gserviceaccount.com"}'),
 ('qa:service_account:api-sa', $1, 'service_account', 'qa', 'api-sa@proj-1.iam.gserviceaccount.com', '{"project":"proj-1"}'),
 ('qa:service_account:short', $1, 'service_account', 'qa', 'short', '{}'),
 ('qa:bucket:assets', $1, 'bucket', 'qa', 'assets', '{}'),
 ('qa:firestore_database:assets', $1, 'firestore_database', 'qa', 'assets', '{"project": 7}');
UPDATE icg_entities SET parent_id = 'qa:project:proj-1' WHERE workspace_id = $1 AND id IN ('qa:bucket:assets', 'qa:firestore_database:assets')
`

func TestICGResourceKeysFixture(t *testing.T) {
	base := os.Getenv(confTestDSNEnv)
	if base == "" {
		t.Skipf("set %s to run the resource key test", confTestDSNEnv)
	}
	pool := localDBBoot(t, base)
	const ws = "KEY-FIXTURE"
	for _, stmt := range strings.Split(resKeyFixtureSQL, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := pool.Exec(context.Background(), stmt, ws); err != nil {
			t.Fatalf("seed: %v\n%s", err, stmt)
		}
	}
	got := tboxRows(t, pool, `SELECT entity_id, coalesce(resource_key, '-') || '|' || reason FROM icg_resource_keys WHERE workspace_id = $1`, ws)
	const sa = "gcp/global/service_account/api-sa@proj-1.iam.gserviceaccount.com"
	tboxAssertEqual(t, "icg_resource_keys", map[string]string{
		"qa:project:proj-1":            "-|no_scope",
		"api-sa":                       sa + "|email",
		"qa:service_account:api-sa":    sa + "|email",
		"qa:service_account:short":     "-|no_scope",
		"qa:bucket:assets":             "gcp/proj-1/bucket/assets|scope",
		"qa:firestore_database:assets": "gcp/proj-1/firestore_database/assets|scope",
	}, got)
	resKeyAssertGoEqual(t, pool, ws)
}

// TestICGResourceKeysViewEqualsGo proves on a copy of the live ICG tables that the view equals EntityResourceKey.
// It logs counts only, never names.
func TestICGResourceKeysViewEqualsGo(t *testing.T) {
	base, source := os.Getenv(confTestDSNEnv), os.Getenv(icgCompatSourceEnv)
	if base == "" || source == "" {
		t.Skipf("set %s and %s to run the live key check", confTestDSNEnv, icgCompatSourceEnv)
	}
	pool := icgCompatBootCopy(t, base, source)
	view := resKeyAssertGoEqual(t, pool, "")

	reasons, shared := map[string]int{}, map[string]int{}
	for id, row := range view {
		key, reason, _ := strings.Cut(row, "|")
		reasons[reason]++
		if key != "-" {
			wsID, _, _ := strings.Cut(id, "/")
			shared[wsID+"|"+key]++
		}
	}
	joined := 0
	for _, n := range shared {
		if n > 1 {
			joined++
		}
	}
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("reason %s: %d entities", k, reasons[k])
	}
	t.Logf("keys shared by more than one entity id in one workspace: %d", joined)
}

// resKeyAssertGoEqual compares the view with EntityResourceKey for one workspace, or for all when ws is empty.
func resKeyAssertGoEqual(t *testing.T, pool *pgxpool.Pool, ws string) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT workspace_id, id, type_id, name, metadata, coalesce(parent_id, '') FROM icg_entities
		WHERE $1 = '' OR workspace_id = $1`, ws)
	if err != nil {
		t.Fatalf("entities: %v", err)
	}
	defer rows.Close()
	byKey := map[string]icg.Entity{}
	parents := map[string]string{}
	for rows.Next() {
		var wsID, parent string
		var e icg.Entity
		var meta []byte
		if err := rows.Scan(&wsID, &e.ID, &e.TypeID, &e.Name, &meta, &parent); err != nil {
			t.Fatalf("scan entity: %v", err)
		}
		e.Metadata = json.RawMessage(meta)
		byKey[wsID+"/"+e.ID] = e
		parents[wsID+"/"+e.ID] = parent
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("entities rows: %v", err)
	}
	want := map[string]string{}
	for k, e := range byKey {
		wsID, _, _ := strings.Cut(k, "/")
		var parent *icg.Entity
		if p, ok := byKey[wsID+"/"+parents[k]]; ok && parents[k] != "" {
			parent = &p
		}
		key, reason := icgapp.EntityResourceKey(e, parent)
		if key == "" {
			key = "-"
		}
		want[k] = key + "|" + reason
	}
	got := tboxRows(t, pool, `SELECT workspace_id || '/' || entity_id, coalesce(resource_key, '-') || '|' || reason
		FROM icg_resource_keys WHERE $1 = '' OR workspace_id = $1`, ws)
	tboxAssertEqual(t, "icg_resource_keys equals EntityResourceKey", want, got)
	return got
}
