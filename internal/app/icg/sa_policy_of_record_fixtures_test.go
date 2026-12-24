package icgapp_test

// CD-ICG-SA-POLICY-OF-RECORD, task T03: the saved fixtures in config/icg-fixtures prove the rule of the policy v3.
// The rule comes from the migration file, so the migration and the fixtures cannot drift apart.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

const (
	policyV3ID      = "service-must-use-dedicated-sa-v3"
	policyUpSQL     = "../../infra/postgres/migrations/0154_icg_sa_policy_of_record.up.sql"
	repoRootFromPkg = "../../.."
)

// policyRow is the INSERT row of the policy v3: id, domain, severity, rule.
var policyRow = regexp.MustCompile(`(?s)'` + policyV3ID + `',\s*'(\w+)',\s*'(\w+)',\s*'(\{.*?\})',\s*'`)

// policyOfRecord reads the policy v3 from the migration file. It fails if the file has no row or more than one.
func policyOfRecord(t *testing.T) icg.Policy {
	t.Helper()
	sql, err := os.ReadFile(policyUpSQL)
	if err != nil {
		t.Fatalf("read the migration: %v", err)
	}
	rows := policyRow.FindAllStringSubmatch(string(sql), -1)
	if len(rows) != 1 {
		t.Fatalf("the migration has %d rows for %s, want exactly 1", len(rows), policyV3ID)
	}
	if !json.Valid([]byte(rows[0][3])) {
		t.Fatalf("the rule of %s is not valid JSON: %s", policyV3ID, rows[0][3])
	}
	return icg.Policy{ID: policyV3ID, Domain: icg.PolicyDomain(rows[0][1]), Severity: icg.PolicySeverity(rows[0][2]), Rule: json.RawMessage(rows[0][3]), Active: true}
}

func fixtureService(t *testing.T, p icg.Policy) *icgapp.Service {
	t.Helper()
	store := &catalogStore{fakeStore: newFakeStore(), types: []icg.EntityType{{ID: "service"}, {ID: "firebase_hosting_site"}}}
	return icgapp.NewService(store, &fakePolicyStore{policies: []icg.Policy{p}})
}

// v3Fixtures reads the saved fixtures of the policy v3 from the folder of the repository.
func v3Fixtures(t *testing.T) []icgapp.SavedFixture {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoRootFromPkg, "config", "icg-fixtures", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out []icgapp.SavedFixture
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		var sf icgapp.SavedFixture
		if err := json.Unmarshal(data, &sf); err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		if sf.PolicyTested == policyV3ID {
			out = append(out, sf)
		}
	}
	return out
}

func TestPolicyOfRecordV3_EachSavedFixtureGivesItsExpectedResult(t *testing.T) {
	svc := fixtureService(t, policyOfRecord(t))
	fixtures := v3Fixtures(t)
	if len(fixtures) == 0 {
		t.Fatal("no saved fixture for the policy v3 in config/icg-fixtures")
	}
	for _, sf := range fixtures {
		t.Run(sf.Name, func(t *testing.T) {
			res, err := svc.TestPolicy(context.Background(), policyV3ID, sf.Fixture)
			if err != nil {
				t.Fatalf("test the policy: %v", err)
			}
			if res.Result != sf.ExpectedResult {
				t.Errorf("result %q, want %q (%s)", res.Result, sf.ExpectedResult, res.Detail)
			}
		})
	}
}

// The fixtures must cover the cases of the card, and the other types and values that the rule must not catch.
func TestPolicyOfRecordV3_TheSavedFixturesCoverTheCases(t *testing.T) {
	got := map[string]string{}
	for _, sf := range v3Fixtures(t) {
		got[sf.Name] = sf.ExpectedResult
	}
	want := map[string]string{
		"sa-v3-legacy-dev-fails":               "fail",
		"sa-v3-legacy-prod-fails":              "fail",
		"sa-v3-dedicated-a-passes":             "pass",
		"sa-v3-dedicated-b-passes":             "pass",
		"sa-v3-empty-string-fails":             "fail",
		"sa-v3-absent-key-fails":               "fail",
		"sa-v3-spaces-fails":                   "fail",
		"sa-v3-static-site-not-checked-passes": "pass",
	}
	for name, expected := range want {
		if got[name] != expected {
			t.Errorf("fixture %s: expected result %q, want %q", name, got[name], expected)
		}
	}
}

// The regression runner of icg.test-policy (fixture_name=*) runs the saved fixtures from the root of the repository.
func TestPolicyOfRecordV3_TheRegressionRunnerPassesEveryFixture(t *testing.T) {
	svc := fixtureService(t, policyOfRecord(t))
	t.Chdir(repoRootFromPkg)
	summary, err := svc.TestPolicyAll(context.Background())
	if err != nil {
		t.Fatalf("run the fixtures: %v", err)
	}
	for _, f := range summary.Failures {
		if f.PolicyID == policyV3ID {
			t.Errorf("the fixtures of the policy v3 failed: %+v", f)
		}
	}
	if summary.Passed < 8 {
		t.Errorf("the runner passed %d fixtures, want at least 8: %+v", summary.Passed, summary)
	}
}

// A rule that lost the option required must fail the fixtures with an empty account: the test sees the drift.
func TestPolicyOfRecordV3_ARuleWithoutRequiredFailsTheEmptyAccountFixtures(t *testing.T) {
	p := policyOfRecord(t)
	var rule map[string]any
	if err := json.Unmarshal(p.Rule, &rule); err != nil {
		t.Fatal(err)
	}
	delete(rule, "required")
	p.Rule, _ = json.Marshal(rule)
	svc := fixtureService(t, p)
	broken := 0
	for _, sf := range v3Fixtures(t) {
		if res, err := svc.TestPolicy(context.Background(), policyV3ID, sf.Fixture); err != nil || res.Result != sf.ExpectedResult {
			broken++
		}
	}
	if broken != 3 {
		t.Errorf("%d fixtures break without required, want 3 (empty string, absent key, spaces)", broken)
	}
}
