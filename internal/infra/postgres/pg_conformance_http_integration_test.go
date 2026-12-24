//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	raghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// confTestDSNEnv names a database on a local server. When it is set, dmBoot creates one throwaway database for each test there.
const confTestDSNEnv = "UKAR_CONFTEST_PG_DSN"

// confBoot returns a migrated pool on a throwaway database.
func confBoot(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _, _ := dmBoot(t)
	return pool
}

// TestConformanceCheck_HTTP_RealDB is the regression test of
// CD-ARCH-CONFORMANCE-ARCHTEST T01. A manifest payload with a JSON null array
// made R4 fail, and the whole tool answered HTTP 500.
func TestConformanceCheck_HTTP_RealDB(t *testing.T) {
	pool := confBoot(t)
	ctx := context.Background()
	const ws = "ws-conf-http"
	seedManifest(t, pool, ws, "svc-null", `{"EnvVars": null, "Services": null, "Subscriptions": null}`)
	seedManifest(t, pool, ws, "svc-mixed",
		`{"EnvVars": [5, {"Secret": true}, {"Key": "FOO", "Secret": "yes"}], "Services": ["x", {"Name": "api"}], "Subscriptions": [null, "sub-a"]}`)

	checker := postgres.NewConformanceChecker(pool)
	want := checker.RuleNames()
	if len(want) == 0 {
		t.Fatal("the production rule registry is empty")
	}

	t.Run("valid workspace: every rule runs with no error", func(t *testing.T) {
		code, results := postConformance(t, checker, ws)
		if code != http.StatusOK {
			t.Fatalf("status: want 200, got %d", code)
		}
		if got := ruleIDs(results); !reflect.DeepEqual(got, want) {
			t.Fatalf("rule ids: want %v, got %v", want, got)
		}
		for _, r := range results {
			if r.Error != "" {
				t.Errorf("rule %s: want no error, got %q", r.Rule, r.Error)
			}
		}
		r4 := confFindResult(t, results, "unregistered-cloud-object")
		for _, fqn := range []string{"svc-mixed/dev/env:FOO", "svc-mixed/dev/service:api", "svc-mixed/dev/sub:sub-a"} {
			if !hasViolation(r4, fqn) {
				t.Errorf("R4: want violation %s, got %v", fqn, r4.Violations)
			}
		}
		if len(r4.Violations) != 3 {
			t.Errorf("R4: want 3 violations, got %d: %v", len(r4.Violations), r4.Violations)
		}
	})

	t.Run("one rule fails: it gets an error, the others keep results", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `ALTER TABLE deploy_manifests RENAME TO deploy_manifests_conf_off`); err != nil {
			t.Fatalf("rename table: %v", err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(ctx, `ALTER TABLE deploy_manifests_conf_off RENAME TO deploy_manifests`); err != nil {
				t.Errorf("restore table: %v", err)
			}
		})
		code, results := postConformance(t, checker, ws)
		if code != http.StatusOK {
			t.Fatalf("status: want 200, got %d", code)
		}
		if got := ruleIDs(results); !reflect.DeepEqual(got, want) {
			t.Fatalf("rule ids: want %v, got %v", want, got)
		}
		for _, r := range results {
			if r.Rule == "unregistered-cloud-object" {
				if r.Passed || !strings.Contains(r.Error, "SQLSTATE 42P01") {
					t.Errorf("R4: want Passed=false and SQLSTATE 42P01, got Passed=%v Error=%q", r.Passed, r.Error)
				}
				continue
			}
			if r.Error != "" {
				t.Errorf("rule %s: want no error, got %q", r.Rule, r.Error)
			}
		}
	})

	t.Run("database down: the request fails, not 200", func(t *testing.T) {
		down, err := pgxpool.NewWithConfig(ctx, pool.Config())
		if err != nil {
			t.Fatalf("second pool: %v", err)
		}
		down.Close()
		code, _ := postConformance(t, postgres.NewConformanceChecker(down), ws)
		if code == http.StatusOK {
			t.Fatal("status: want an error status for a closed pool, got 200")
		}
	})
}

// postConformance serves the real Tier-B handler with checker and posts one
// conformance-check request. It returns the status and the decoded results.
func postConformance(t *testing.T, checker *postgres.PgConformanceChecker, ws string) (int, []domainmap.ConformanceResult) {
	t.Helper()
	h := raghttp.NewDomainMapTierBHandlers(nil, nil, dmapp.NewConformanceService(checker), nil, nil, nil, nil, nil, nil, "", nil)
	mux := http.NewServeMux()
	h.Register(mux)
	body, _ := json.Marshal(map[string]string{"workspace_id": ws})
	req := httptest.NewRequest(http.MethodPost, "/tools/domainmap.conformance-check", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}
	var out struct {
		Results []domainmap.ConformanceResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, rec.Body.String())
	}
	return rec.Code, out.Results
}

func seedManifest(t *testing.T, pool *pgxpool.Pool, ws, service, payload string) {
	t.Helper()
	const q = `INSERT INTO deploy_manifests (workspace_id, service, env, payload, updated_at)
VALUES ($1, $2, 'dev', $3::jsonb, now())`
	if _, err := pool.Exec(context.Background(), q, ws, service, payload); err != nil {
		t.Fatalf("seed manifest %s: %v", service, err)
	}
}

func ruleIDs(results []domainmap.ConformanceResult) []string {
	ids := make([]string, len(results))
	for i, r := range results {
		ids[i] = r.Rule
	}
	return ids
}

func hasViolation(r domainmap.ConformanceResult, fqn string) bool {
	for _, v := range r.Violations {
		if v.FQN == fqn {
			return true
		}
	}
	return false
}
