// Package httpapi_test — snake_case serialisation tests for IaC and ADO domains (CD-714).
package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// ── iac.IaCDomain ─────────────────────────────────────────────────────────────

func TestIaCDomainCasingSnakeCase(t *testing.T) {
	d := iac.IaCDomain{
		Name:      "payments-db",
		Status:    iac.DomainStatusPlanned,
		DependsOn: []string{"core-infra"},
		Resources: []iac.Resource{
			{Kind: "gcp_cloudsql", Name: "db", Attrs: map[string]string{"region": "us-central1"}},
		},
	}
	m := mustMarshal(t, d)

	assertKey(t, m, "name")
	assertKey(t, m, "status")
	assertKey(t, m, "depends_on")
	assertKey(t, m, "resources")

	refuseKey(t, m, "Name")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "DependsOn")
	refuseKey(t, m, "Resources")
}

// ── iac.Resource ──────────────────────────────────────────────────────────────

func TestIaCResourceCasingSnakeCase(t *testing.T) {
	r := iac.Resource{
		Kind:  "gcp_cloud_run_service",
		Name:  "api-svc",
		Attrs: map[string]string{"region": "us-central1"},
	}
	m := mustMarshal(t, r)

	assertKey(t, m, "kind")
	assertKey(t, m, "name")
	assertKey(t, m, "attrs")

	refuseKey(t, m, "Kind")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Attrs")
}

// ── iac.Plan ──────────────────────────────────────────────────────────────────

func TestIaCPlanCasingSnakeCase(t *testing.T) {
	p := iac.Plan{
		Domain:  "payments-db",
		Adds:    []iac.Resource{{Kind: "gcp_cloudsql", Name: "db", Attrs: map[string]string{}}},
		Changes: []iac.Resource{},
		Deletes: []iac.Resource{},
	}
	m := mustMarshal(t, p)

	assertKey(t, m, "domain")
	assertKey(t, m, "adds")
	assertKey(t, m, "changes")
	assertKey(t, m, "deletes")

	refuseKey(t, m, "Domain")
	refuseKey(t, m, "Adds")
	refuseKey(t, m, "Changes")
	refuseKey(t, m, "Deletes")
}

// ── iac.DriftReport / Drift ───────────────────────────────────────────────────

func TestIaCDriftReportCasingSnakeCase(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{
				Domain:   "payments-db",
				Resource: "db",
				Kind:     iac.DriftKindChanged,
				Field:    "region",
				Want:     "us-central1",
				Got:      "us-east1",
			},
		},
	}
	m := mustMarshal(t, report)

	assertKey(t, m, "drifts")
	refuseKey(t, m, "Drifts")

	drifts, ok := m["drifts"].([]any)
	if !ok || len(drifts) == 0 {
		t.Fatal("drifts must be a non-empty array")
	}
	d := drifts[0].(map[string]any)

	assertKey(t, d, "domain")
	assertKey(t, d, "resource")
	assertKey(t, d, "kind")
	assertKey(t, d, "field")
	assertKey(t, d, "want")
	assertKey(t, d, "got")

	refuseKey(t, d, "Domain")
	refuseKey(t, d, "Resource")
	refuseKey(t, d, "Kind")
	refuseKey(t, d, "Field")
	refuseKey(t, d, "Want")
	refuseKey(t, d, "Got")
}

// ── iac.ConfigKey ─────────────────────────────────────────────────────────────

func TestIaCConfigKeyCasingSnakeCase(t *testing.T) {
	k := iac.ConfigKey{
		Name:   "DATABASE_URL",
		Env:    iac.ConfigEnvDev,
		Value:  "postgres://localhost/db",
		Secret: false,
	}
	m := mustMarshal(t, k)

	assertKey(t, m, "name")
	assertKey(t, m, "env")
	assertKey(t, m, "value")
	assertKey(t, m, "secret")

	refuseKey(t, m, "Name")
	refuseKey(t, m, "Env")
	refuseKey(t, m, "Value")
	refuseKey(t, m, "Secret")
}

// ── iac.ParityResult ──────────────────────────────────────────────────────────

func TestIaCParityResultCasingSnakeCase(t *testing.T) {
	pr := iac.ParityResult{
		Name:      "DB_URL",
		Missing:   []iac.ConfigEnv{iac.ConfigEnvStaging},
		Divergent: []iac.ConfigEnv{},
	}
	m := mustMarshal(t, pr)

	assertKey(t, m, "name")
	assertKey(t, m, "missing")
	assertKey(t, m, "divergent")

	refuseKey(t, m, "Name")
	refuseKey(t, m, "Missing")
	refuseKey(t, m, "Divergent")
}

// ── adopr.PullRequest ─────────────────────────────────────────────────────────

func TestADOPRCasingSnakeCase(t *testing.T) {
	now := time.Now()
	pr := adopr.PullRequest{
		ID:           42,
		RepositoryID: "repo-1",
		ProjectID:    "proj-1",
		Title:        "feat: add feature",
		Description:  "some desc",
		Status:       adopr.PRStatusActive,
		IsDraft:      false,
		SourceBranch: "feature/foo",
		TargetBranch: "main",
		Author:       adopr.Identity{ID: "user-1", DisplayName: "Alice", UniqueName: "alice@example.com"},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	m := mustMarshal(t, pr)

	assertKey(t, m, "id")
	assertKey(t, m, "repository_id")
	assertKey(t, m, "project_id")
	assertKey(t, m, "title")
	assertKey(t, m, "description")
	assertKey(t, m, "status")
	assertKey(t, m, "is_draft")
	assertKey(t, m, "source_branch")
	assertKey(t, m, "target_branch")
	assertKey(t, m, "author")
	assertKey(t, m, "reviewers")
	assertKey(t, m, "threads")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")
	assertKey(t, m, "merge_commit")
	assertKey(t, m, "url")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "RepositoryID")
	refuseKey(t, m, "ProjectID")
	refuseKey(t, m, "Title")
	refuseKey(t, m, "IsDraft")
	refuseKey(t, m, "SourceBranch")
	refuseKey(t, m, "TargetBranch")
	refuseKey(t, m, "Author")
	refuseKey(t, m, "Reviewers")
	refuseKey(t, m, "Threads")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
	refuseKey(t, m, "MergeCommit")
	refuseKey(t, m, "URL")
}

// ── adopr.Identity (nested) ───────────────────────────────────────────────────

func TestADOIdentityCasingSnakeCase(t *testing.T) {
	ident := adopr.Identity{
		ID:          "user-1",
		DisplayName: "Alice",
		UniqueName:  "alice@example.com",
	}
	m := mustMarshal(t, ident)

	assertKey(t, m, "id")
	assertKey(t, m, "display_name")
	assertKey(t, m, "unique_name")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "DisplayName")
	refuseKey(t, m, "UniqueName")
}

// ── adopr.CommentThread / Comment ─────────────────────────────────────────────

func TestADOCommentThreadCasingSnakeCase(t *testing.T) {
	now := time.Now()
	thread := adopr.CommentThread{
		ID:     1,
		Status: adopr.CommentStatusActive,
		Comments: []adopr.Comment{
			{
				ID:          10,
				Content:     "looks good",
				AuthorID:    "u1",
				AuthorName:  "Alice",
				PublishedAt: now,
				UpdatedAt:   now,
				IsDeleted:   false,
			},
		},
		FilePath: "main.go",
		Line:     42,
	}
	m := mustMarshal(t, thread)

	assertKey(t, m, "id")
	assertKey(t, m, "status")
	assertKey(t, m, "comments")
	assertKey(t, m, "file_path")
	assertKey(t, m, "line")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "Comments")
	refuseKey(t, m, "FilePath")
	refuseKey(t, m, "Line")

	comments, ok := m["comments"].([]any)
	if !ok || len(comments) == 0 {
		t.Fatal("comments must be a non-empty array")
	}
	c := comments[0].(map[string]any)

	assertKey(t, c, "id")
	assertKey(t, c, "content")
	assertKey(t, c, "author_id")
	assertKey(t, c, "author_name")
	assertKey(t, c, "published_at")
	assertKey(t, c, "updated_at")
	assertKey(t, c, "is_deleted")

	refuseKey(t, c, "ID")
	refuseKey(t, c, "Content")
	refuseKey(t, c, "AuthorID")
	refuseKey(t, c, "AuthorName")
	refuseKey(t, c, "PublishedAt")
	refuseKey(t, c, "UpdatedAt")
	refuseKey(t, c, "IsDeleted")
}

// ── adoops.Pipeline ───────────────────────────────────────────────────────────

func TestADOOpsPipelineCasingSnakeCase(t *testing.T) {
	p := adoops.Pipeline{
		ID:        7,
		ProjectID: "proj-1",
		Name:      "ci-build",
		Folder:    "\\pipelines",
		Revision:  3,
	}
	m := mustMarshal(t, p)

	assertKey(t, m, "id")
	assertKey(t, m, "project_id")
	assertKey(t, m, "name")
	assertKey(t, m, "folder")
	assertKey(t, m, "revision")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "ProjectID")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Folder")
	refuseKey(t, m, "Revision")
}

// ── adoops.PipelineRun ────────────────────────────────────────────────────────

func TestADOOpsPipelineRunCasingSnakeCase(t *testing.T) {
	now := time.Now()
	run := adoops.PipelineRun{
		ID:           101,
		ProjectID:    "proj-1",
		PipelineID:   7,
		PipelineName: "ci-build",
		RunName:      "run-101",
		State:        adoops.PipelineRunStateCompleted,
		Result:       adoops.PipelineRunResultSucceeded,
		CreatedDate:  now,
		FinishedDate: &now,
		URL:          "https://dev.azure.com/...",
	}
	m := mustMarshal(t, run)

	assertKey(t, m, "id")
	assertKey(t, m, "project_id")
	assertKey(t, m, "pipeline_id")
	assertKey(t, m, "pipeline_name")
	assertKey(t, m, "run_name")
	assertKey(t, m, "state")
	assertKey(t, m, "result")
	assertKey(t, m, "created_date")
	assertKey(t, m, "finished_date")
	assertKey(t, m, "url")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "ProjectID")
	refuseKey(t, m, "PipelineID")
	refuseKey(t, m, "PipelineName")
	refuseKey(t, m, "RunName")
	refuseKey(t, m, "State")
	refuseKey(t, m, "Result")
	refuseKey(t, m, "CreatedDate")
	refuseKey(t, m, "FinishedDate")
	refuseKey(t, m, "URL")
}

// ── adoops.TestPlan ───────────────────────────────────────────────────────────

func TestADOOpsTestPlanCasingSnakeCase(t *testing.T) {
	now := time.Now()
	plan := adoops.TestPlan{
		ID:          5,
		ProjectID:   "proj-1",
		Name:        "Regression Suite",
		AreaPath:    "\\Area",
		Iteration:   "Sprint 1",
		State:       "Active",
		Description: "desc",
		StartDate:   &now,
		EndDate:     &now,
	}
	m := mustMarshal(t, plan)

	assertKey(t, m, "id")
	assertKey(t, m, "project_id")
	assertKey(t, m, "name")
	assertKey(t, m, "area_path")
	assertKey(t, m, "iteration")
	assertKey(t, m, "state")
	assertKey(t, m, "description")
	assertKey(t, m, "start_date")
	assertKey(t, m, "end_date")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "ProjectID")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "AreaPath")
	refuseKey(t, m, "Iteration")
	refuseKey(t, m, "State")
	refuseKey(t, m, "Description")
	refuseKey(t, m, "StartDate")
	refuseKey(t, m, "EndDate")
}

// ── adoops.TestRun ────────────────────────────────────────────────────────────

func TestADOOpsTestRunCasingSnakeCase(t *testing.T) {
	now := time.Now()
	run := adoops.TestRun{
		ID:            20,
		ProjectID:     "proj-1",
		PlanID:        5,
		Name:          "Smoke Run",
		State:         adoops.TestRunStateCompleted,
		TotalTests:    10,
		PassedTests:   9,
		FailedTests:   1,
		StartedDate:   &now,
		CompletedDate: &now,
	}
	m := mustMarshal(t, run)

	assertKey(t, m, "id")
	assertKey(t, m, "project_id")
	assertKey(t, m, "plan_id")
	assertKey(t, m, "name")
	assertKey(t, m, "state")
	assertKey(t, m, "total_tests")
	assertKey(t, m, "passed_tests")
	assertKey(t, m, "failed_tests")
	assertKey(t, m, "started_date")
	assertKey(t, m, "completed_date")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "ProjectID")
	refuseKey(t, m, "PlanID")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "State")
	refuseKey(t, m, "TotalTests")
	refuseKey(t, m, "PassedTests")
	refuseKey(t, m, "FailedTests")
	refuseKey(t, m, "StartedDate")
	refuseKey(t, m, "CompletedDate")
}

// ── adoops.TestCase ───────────────────────────────────────────────────────────

func TestADOOpsTestCaseCasingSnakeCase(t *testing.T) {
	tc := adoops.TestCase{
		ID:         99,
		Title:      "Login with valid creds",
		Priority:   1,
		State:      "Ready",
		SuiteID:    3,
		AssignedTo: "alice",
	}
	m := mustMarshal(t, tc)

	assertKey(t, m, "id")
	assertKey(t, m, "title")
	assertKey(t, m, "priority")
	assertKey(t, m, "state")
	assertKey(t, m, "suite_id")
	assertKey(t, m, "assigned_to")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Title")
	refuseKey(t, m, "Priority")
	refuseKey(t, m, "State")
	refuseKey(t, m, "SuiteID")
	refuseKey(t, m, "AssignedTo")
}

// ── HTTP boundary: iac.domain-init emits slim {ack, name} ───────────────────
// CD-723: domain-init is a mutating create; full domain detail via iac.domain-get.

func TestIaCDomainInitHTTPCasing(t *testing.T) {
	h := newIaCHandlers(
		&fakeIaCConfigSvc{},
		&fakeIaCDomainSvc{},
		&fakeIaCDriftSvc{},
		fakeIaCApplySvc{},
		fakeIaCVizSvc{},
	)

	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"name":"payments-db","depends_on":["core-infra"],"resources":[]}`
	resp, err := http.Post(srv.URL+"/tools/iac.domain-init", "application/json",
		bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, m, "ack")
	assertKey(t, m, "name")

	refuseKey(t, m, "status")
	refuseKey(t, m, "depends_on")
	refuseKey(t, m, "resources")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "DependsOn")
	refuseKey(t, m, "Resources")

	if ack, ok := m["ack"].(bool); !ok || !ack {
		t.Errorf("want ack=true, got %v", m["ack"])
	}
	if m["name"] != "payments-db" {
		t.Errorf("want name=payments-db, got %v", m["name"])
	}
}

// compile-time reference to keep adoops import used
var _ = adoops.TestRunStateCompleted
