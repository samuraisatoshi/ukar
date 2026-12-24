//go:build integration

package postgres_test

// CD-ICG-SA-POLICY-OF-RECORD: migration 0154 adds the policy of record for the account of a service entity
// and turns the two v2 policies off. The checks run on a real database with every migration applied.

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const (
	policyUpFile   = "migrations/0154_icg_sa_policy_of_record.up.sql"
	policyDownFile = "migrations/0154_icg_sa_policy_of_record.down.sql"
	policyV3       = "service-must-use-dedicated-sa-v3"
	policyWS       = "ws-sa-policy-record-test"
)

var policyV2IDs = []string{"service-must-use-dedicated-sa-v2", "service-must-use-sa-v2"}

const legacyDev = "acme-api-service@acme-api-dev.iam.gserviceaccount.com"

// seedV2 makes the two v2 policies exist and active, in the shape of the live database.
func seedV2(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	rules := map[string]string{
		"service-must-use-sa-v2":           `{"for_type":"service","message":"x","condition":"metadata.service_account != null && metadata.service_account != \"\""}`,
		"service-must-use-dedicated-sa-v2": `{"check":"metadata_not_in","field":"service_account","for_type":"service","message":"x","forbidden_values":["` + legacyDev + `"]}`,
	}
	for id, rule := range rules {
		if _, err := pool.Exec(context.Background(), `INSERT INTO icg_policies (id, domain, severity, rule, description) VALUES ($1, 'iam', 'violation', $2::jsonb, 'v2')
			ON CONFLICT (id) DO UPDATE SET active = true`, id, rule); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
}

func isActive(t *testing.T, pool *pgxpool.Pool, id string) (active, exists bool) {
	t.Helper()
	err := pool.QueryRow(context.Background(), `SELECT active FROM icg_policies WHERE id = $1`, id).Scan(&active)
	return active, err == nil
}

// activeAccountPolicies lists the active policies that hold an account rule for the type service.
func activeAccountPolicies(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id FROM icg_policies WHERE active AND rule->>'for_type' = 'service'
		AND (rule->>'field' = 'service_account' OR rule->>'condition' LIKE '%metadata.service_account%') ORDER BY id`)
	if err != nil {
		t.Fatalf("list the account policies: %v", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func otherActivePolicies(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM icg_policies WHERE active AND id NOT IN ($1, $2, $3)`,
		policyV3, policyV2IDs[0], policyV2IDs[1]).Scan(&n); err != nil {
		t.Fatalf("count the other policies: %v", err)
	}
	return n
}

// policyOfRecordChecks runs every check of the migration against pool.
func policyOfRecordChecks(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()

	t.Run("the migration inserts the policy v3 with the whole rule", func(t *testing.T) {
		var domain, severity string
		var active bool
		var raw []byte
		if err := pool.QueryRow(ctx, `SELECT domain, severity, active, rule FROM icg_policies WHERE id = $1`, policyV3).Scan(&domain, &severity, &active, &raw); err != nil {
			t.Fatalf("read the policy v3: %v", err)
		}
		if domain != "iam" || severity != "violation" || !active {
			t.Errorf("domain=%s severity=%s active=%v, want iam, violation, active", domain, severity, active)
		}
		var rule struct {
			Check           string   `json:"check"`
			ForType         string   `json:"for_type"`
			Field           string   `json:"field"`
			Required        bool     `json:"required"`
			ForbiddenValues []string `json:"forbidden_values"`
			Message         string   `json:"message"`
		}
		if err := json.Unmarshal(raw, &rule); err != nil {
			t.Fatal(err)
		}
		if rule.Check != "metadata_not_in" || rule.ForType != "service" || rule.Field != "service_account" || !rule.Required || rule.Message == "" {
			t.Errorf("rule = %+v", rule)
		}
		for _, env := range []string{"dev", "qa", "staging", "prod"} {
			if !slices.Contains(rule.ForbiddenValues, "acme-api-service@acme-api-"+env+".iam.gserviceaccount.com") {
				t.Errorf("the legacy account of %s is not forbidden: %v", env, rule.ForbiddenValues)
			}
		}
		if len(rule.ForbiddenValues) != 4 {
			t.Errorf("forbidden_values = %v, want the four legacy accounts only", rule.ForbiddenValues)
		}
	})

	t.Run("the evaluator, on the real stores, fails the legacy and the empty accounts and passes a dedicated one", func(t *testing.T) {
		store := postgres.NewPgICGStore(pool)
		svc := icgapp.NewService(store, nil)
		type caseT struct {
			name, typeID, meta string
			want               string
		}
		cases := []caseT{
			{"legacy-dev", "service", `{"service_account":"acme-api-service@acme-api-dev.iam.gserviceaccount.com"}`, "fail"},
			{"legacy-prod", "service", `{"service_account":"acme-api-service@acme-api-prod.iam.gserviceaccount.com"}`, "fail"},
			{"dedicated-a", "service", `{"service_account":"svc-core-api@acme-api-dev.iam.gserviceaccount.com"}`, "pass"},
			{"dedicated-b", "service", `{"service_account":"svc-web@acme-api-dev.iam.gserviceaccount.com"}`, "pass"},
			{"empty", "service", `{"service_account":""}`, "fail"},
			{"absent", "service", `{"project":"acme-api-dev"}`, "fail"},
			{"spaces", "service", `{"service_account":"   "}`, "fail"},
			{"static-site", "firebase_hosting_site", `{}`, ""},
		}
		ids := map[string]string{}
		for _, c := range cases {
			e := icg.Entity{ID: icgapp.EntityID("dev", c.typeID, c.name), TypeID: c.typeID, Env: "dev", Name: c.name, WorkspaceID: policyWS, Metadata: json.RawMessage(c.meta)}
			if _, err := svc.RegisterEntity(ctx, e); err != nil {
				t.Fatalf("register %s: %v", c.name, err)
			}
			ids[e.ID] = c.name
		}
		report, err := icgapp.NewICGEvaluator(store, postgres.NewPgICGPolicyStore(pool)).EvaluateEnv(ctx, policyWS, "dev")
		if err != nil {
			t.Fatalf("evaluate: %v", err)
		}
		got := map[string]string{}
		for _, run := range report.Runs {
			if run.PolicyID == policyV3 {
				got[ids[run.EntityID]] = run.Status
			}
		}
		for _, c := range cases {
			if got[c.name] != c.want {
				t.Errorf("%s: status %q, want %q (all: %v)", c.name, got[c.name], c.want, got)
			}
		}
	})

	t.Run("the up turns the two v2 policies off, keeps the v3 policy and the others, and a second run changes nothing", func(t *testing.T) {
		seedV2(t, pool)
		others := otherActivePolicies(t, pool)
		var created time.Time
		if err := pool.QueryRow(ctx, `SELECT created_at FROM icg_policies WHERE id = $1`, policyV3).Scan(&created); err != nil {
			t.Fatal(err)
		}
		for run := 1; run <= 2; run++ {
			runMigrationFile(t, pool, policyUpFile)
			for _, id := range policyV2IDs {
				if active, exists := isActive(t, pool, id); !exists || active {
					t.Errorf("run %d: %s exists=%v active=%v, want a row that is off", run, id, exists, active)
				}
			}
			if active, _ := isActive(t, pool, policyV3); !active {
				t.Errorf("run %d: the policy v3 is not active", run)
			}
			if got := activeAccountPolicies(t, pool); !reflect.DeepEqual(got, []string{policyV3}) {
				t.Errorf("run %d: active account policies = %v, want only %s", run, got, policyV3)
			}
			if n := otherActivePolicies(t, pool); n != others {
				t.Errorf("run %d: other active policies = %d, want %d", run, n, others)
			}
			for _, id := range []string{"sa-least-privilege", "bucket-no-legacy-project"} {
				if active, exists := isActive(t, pool, id); !exists || !active {
					t.Errorf("run %d: the policy %s exists=%v active=%v, want it untouched and active", run, id, exists, active)
				}
			}
		}
		var again time.Time
		if err := pool.QueryRow(ctx, `SELECT created_at FROM icg_policies WHERE id = $1`, policyV3).Scan(&again); err != nil || !again.Equal(created) {
			t.Errorf("the second run changed the policy v3: %v -> %v (%v)", created, again, err)
		}
	})

	t.Run("the up does not turn the v2 policies off when the v3 policy is not active", func(t *testing.T) {
		seedV2(t, pool)
		if _, err := pool.Exec(ctx, `UPDATE icg_policies SET active = false WHERE id = $1`, policyV3); err != nil {
			t.Fatal(err)
		}
		runMigrationFile(t, pool, policyUpFile)
		for _, id := range policyV2IDs {
			if active, _ := isActive(t, pool, id); !active {
				t.Errorf("%s went off while the v3 policy is not active: the rule would have no enforcement", id)
			}
		}
		if _, err := pool.Exec(ctx, `UPDATE icg_policies SET active = true WHERE id = $1`, policyV3); err != nil {
			t.Fatal(err)
		}
		runMigrationFile(t, pool, policyUpFile)
		if got := activeAccountPolicies(t, pool); !reflect.DeepEqual(got, []string{policyV3}) {
			t.Errorf("after the v3 policy is active again: active account policies = %v", got)
		}
	})

	t.Run("the down deletes the v3 policy and turns the v2 policies on, and the up can come again", func(t *testing.T) {
		runMigrationFile(t, pool, policyDownFile)
		if _, exists := isActive(t, pool, policyV3); exists {
			t.Error("the down left the policy v3")
		}
		for _, id := range policyV2IDs {
			if active, exists := isActive(t, pool, id); !exists || !active {
				t.Errorf("after down: %s exists=%v active=%v, want active", id, exists, active)
			}
		}
		runMigrationFile(t, pool, policyUpFile)
		if got := activeAccountPolicies(t, pool); !reflect.DeepEqual(got, []string{policyV3}) {
			t.Errorf("after up again: active account policies = %v", got)
		}
	})
}

func TestPgSAPolicyOfRecord(t *testing.T) {
	policyOfRecordChecks(t, kbBoot(t))
}
