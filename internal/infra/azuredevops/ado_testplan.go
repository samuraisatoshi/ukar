package azuredevops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ── DTOs ─────────────────────────────────────────────────────────────────────

// TestPlan is the result of CreateTestPlan.
type TestPlan struct {
	PlanID  int    `json:"plan_id"`
	SuiteID int    `json:"suite_id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
}

// TestSuiteSyncResult is the result of SyncTestSuite.
type TestSuiteSyncResult struct {
	Created   int          `json:"created"`
	Skipped   int          `json:"skipped"`
	Failed    int          `json:"failed"`
	TestCases []TestCaseRef `json:"test_cases"`
	Errors    []string     `json:"errors"`
}

// TestCaseRef is a minimal reference to a created test case.
type TestCaseRef struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

// TestRunLinkResult is the result of LinkTestRun.
type TestRunLinkResult struct {
	Matched  int    `json:"matched"`
	Unmatched int   `json:"unmatched"`
	Updated  int    `json:"updated"`
	Summary  string `json:"summary"`
}

// TestPlanService implements Azure DevOps Test Plans operations.
type TestPlanService struct {
	c *ADOClient
}

// NewTestPlanService constructs a TestPlanService.
func NewTestPlanService(c *ADOClient) *TestPlanService { return &TestPlanService{c: c} }

// ── CreateTestPlan ────────────────────────────────────────────────────────────

// CreateTestPlan creates a new Test Plan for a sprint and returns planId + suiteId + URL.
func (s *TestPlanService) CreateTestPlan(ctx context.Context, org, project, sprintName, areaPath, iteration string) (*TestPlan, error) {
	body := map[string]any{"name": sprintName + " Test Plan"}
	if areaPath != "" {
		body["areaPath"] = areaPath
	}
	if iteration != "" {
		body["iteration"] = iteration
	}

	raw, err := s.c.Post(ctx, project, "testplan/plans", body)
	if err != nil {
		return nil, fmt.Errorf("ado.test-plan-create: %w", err)
	}

	var page struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
		Links struct {
			Web struct{ Href string `json:"href"` } `json:"web"`
		} `json:"_links"`
		URL       string `json:"url"`
		RootSuite struct{ ID int `json:"id"` } `json:"rootSuite"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("ado.test-plan-create: decode: %w", err)
	}

	webURL := page.Links.Web.Href
	if webURL == "" {
		webURL = page.URL
	}

	return &TestPlan{
		PlanID:  page.ID,
		SuiteID: page.RootSuite.ID,
		Name:    page.Name,
		URL:     webURL,
	}, nil
}

// ── SyncTestSuite ─────────────────────────────────────────────────────────────

// SyncTestSuite scans testDir for test functions and creates TestCases in the suite.
// Already-existing test cases (matched by title) are skipped (idempotent).
func (s *TestPlanService) SyncTestSuite(ctx context.Context, org, project string, planID, suiteID int, testDir, stack string) (*TestSuiteSyncResult, error) {
	// Step 1: discover test names from files
	names, scanErr := scanTestNames(testDir, stack)
	if scanErr != nil {
		return nil, fmt.Errorf("ado.test-suite-sync: scan: %w", scanErr)
	}

	// Step 2: fetch existing test cases in the suite (for idempotency)
	existing, err := s.listTestCasesInSuite(ctx, project, planID, suiteID)
	if err != nil {
		return nil, fmt.Errorf("ado.test-suite-sync: list existing: %w", err)
	}
	existingTitles := make(map[string]bool, len(existing))
	for _, tc := range existing {
		existingTitles[tc.Title] = true
	}

	result := &TestSuiteSyncResult{}
	var createdIDs []int

	for _, name := range names {
		if existingTitles[name] {
			result.Skipped++
			continue
		}
		tc, err := s.createTestCase(ctx, project, name, name, testDir)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %s", name, err.Error()))
			continue
		}
		result.Created++
		result.TestCases = append(result.TestCases, TestCaseRef{ID: tc.ID, Title: tc.Title})
		createdIDs = append(createdIDs, tc.ID)
	}

	// Step 3: add newly created cases to the suite in one batch
	if len(createdIDs) > 0 {
		if err := s.addTestCasesToSuite(ctx, project, planID, suiteID, createdIDs); err != nil {
			result.Errors = append(result.Errors, "add-to-suite: "+err.Error())
		}
	}
	return result, nil
}

// ── LinkTestRun ───────────────────────────────────────────────────────────────

// LinkTestRun fetches CI build results and updates matching TestCase outcomes.
func (s *TestPlanService) LinkTestRun(ctx context.Context, org, project string, buildID, planID, suiteID int) (*TestRunLinkResult, error) {
	// Step 1: find runs for this build
	runsRaw, err := s.c.Get(ctx, project, "test/runs", map[string]string{
		"buildId": fmt.Sprintf("%d", buildID),
	})
	if err != nil {
		return nil, fmt.Errorf("ado.test-run-link: list runs: %w", err)
	}

	var runsPage struct {
		Value []struct{ ID int `json:"id"` } `json:"value"`
	}
	if err := json.Unmarshal(runsRaw, &runsPage); err != nil {
		return nil, fmt.Errorf("ado.test-run-link: decode runs: %w", err)
	}
	if len(runsPage.Value) == 0 {
		return &TestRunLinkResult{Summary: "no test runs found for build " + fmt.Sprintf("%d", buildID)}, nil
	}

	runID := runsPage.Value[len(runsPage.Value)-1].ID

	// Step 2: fetch results from the most recent run
	resultsRaw, err := s.c.Get(ctx, project, fmt.Sprintf("test/runs/%d/results", runID), nil)
	if err != nil {
		return nil, fmt.Errorf("ado.test-run-link: list results: %w", err)
	}

	var resultsPage struct {
		Value []struct {
			ID              int    `json:"id"`
			TestCaseTitle   string `json:"testCaseTitle"`
			Outcome         string `json:"outcome"`
			AutomatedTestName string `json:"automatedTestName"`
		} `json:"value"`
	}
	if err := json.Unmarshal(resultsRaw, &resultsPage); err != nil {
		return nil, fmt.Errorf("ado.test-run-link: decode results: %w", err)
	}

	// Step 3: fetch existing TestCases in suite to match by title
	existing, err := s.listTestCasesInSuite(ctx, project, planID, suiteID)
	if err != nil {
		return nil, fmt.Errorf("ado.test-run-link: list suite cases: %w", err)
	}
	suiteByTitle := make(map[string]int, len(existing))
	for _, tc := range existing {
		suiteByTitle[tc.Title] = tc.ID
	}

	// Step 4: build outcome updates
	type outcomeUpdate struct {
		ID      int    `json:"id"`
		Outcome string `json:"outcome"`
		State   string `json:"state"`
	}
	var updates []outcomeUpdate
	result := &TestRunLinkResult{}

	for _, r := range resultsPage.Value {
		title := r.TestCaseTitle
		if title == "" {
			title = r.AutomatedTestName
		}
		if _, ok := suiteByTitle[title]; ok {
			updates = append(updates, outcomeUpdate{
				ID:      r.ID,
				Outcome: normaliseOutcome(r.Outcome),
				State:   "Completed",
			})
			result.Matched++
		} else {
			result.Unmatched++
		}
	}

	if len(updates) > 0 {
		if _, err := s.c.PatchJSON(ctx, project, fmt.Sprintf("test/runs/%d/results", runID), updates); err != nil {
			return nil, fmt.Errorf("ado.test-run-link: update outcomes: %w", err)
		}
		result.Updated = len(updates)
	}

	result.Summary = fmt.Sprintf("run %d: %d matched, %d unmatched, %d updated", runID, result.Matched, result.Unmatched, result.Updated)
	return result, nil
}

// ── private helpers ───────────────────────────────────────────────────────────

func (s *TestPlanService) createTestCase(ctx context.Context, project, title, automatedTestName, storage string) (*TestCaseRef, error) {
	fields := []map[string]any{
		{"op": "add", "path": "/fields/System.Title", "value": title},
		{"op": "add", "path": "/fields/Microsoft.VSTS.TCM.AutomatedTestName", "value": automatedTestName},
		{"op": "add", "path": "/fields/Microsoft.VSTS.TCM.AutomatedTestStorage", "value": storage},
		{"op": "add", "path": "/fields/Microsoft.VSTS.TCM.AutomationStatus", "value": "Automated"},
	}
	raw, err := s.c.Patch(ctx, project, "wit/workitems/$Test%20Case", fields)
	if err != nil {
		return nil, err
	}
	var item struct {
		ID     int                    `json:"id"`
		Fields map[string]interface{} `json:"fields"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	tc := &TestCaseRef{ID: item.ID, Title: title}
	if t, ok := item.Fields["System.Title"].(string); ok && t != "" {
		tc.Title = t
	}
	return tc, nil
}

func (s *TestPlanService) addTestCasesToSuite(ctx context.Context, project string, planID, suiteID int, ids []int) error {
	body := make([]map[string]any, len(ids))
	for i, id := range ids {
		body[i] = map[string]any{"workItem": map[string]any{"id": id}}
	}
	path := fmt.Sprintf("testplan/plans/%d/suites/%d/testcases", planID, suiteID)
	_, err := s.c.Post(ctx, project, path, body)
	return err
}

func (s *TestPlanService) listTestCasesInSuite(ctx context.Context, project string, planID, suiteID int) ([]TestCaseRef, error) {
	path := fmt.Sprintf("testplan/plans/%d/suites/%d/testcases", planID, suiteID)
	raw, err := s.c.Get(ctx, project, path, nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		Value []struct {
			WorkItem struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"workItem"`
		} `json:"value"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	out := make([]TestCaseRef, len(page.Value))
	for i, v := range page.Value {
		out[i] = TestCaseRef{ID: v.WorkItem.ID, Title: v.WorkItem.Name}
	}
	return out, nil
}

// normaliseOutcome maps ADO run result outcomes to TestCase outcome strings.
func normaliseOutcome(o string) string {
	switch strings.ToLower(o) {
	case "passed":
		return "Passed"
	case "failed":
		return "Failed"
	case "blocked", "notexecuted":
		return "Blocked"
	default:
		return "NotExecuted"
	}
}

// ── test file scanner ─────────────────────────────────────────────────────────

var testPatterns = map[string]*regexp.Regexp{
	".ts":   regexp.MustCompile(`(?:it|test)\s*\(\s*['"]([^'"]+)['"]`),
	".spec.ts": regexp.MustCompile(`(?:it|test)\s*\(\s*['"]([^'"]+)['"]`),
	".py":   regexp.MustCompile(`def (test_\w+)`),
	".cs":   regexp.MustCompile(`public\s+(?:void|Task)\s+(Test\w+|[A-Z]\w+)\s*\(`),
	".java": regexp.MustCompile(`public\s+void\s+(\w+)\s*\(`),
	".kt":   regexp.MustCompile(`fun\s+(\w+)\s*\(`),
}

// stackExtensions maps stack hint → file extensions to scan.
var stackExtensions = map[string][]string{
	"typescript": {".ts"},
	"python":     {".py"},
	"csharp":     {".cs"},
	"java":       {".java", ".kt"},
	"kotlin":     {".kt"},
	"go":         {"_test.go"},
}

var goTestPattern = regexp.MustCompile(`func (Test\w+)\s*\(`)

func scanTestNames(testDir, stack string) ([]string, error) {
	if _, err := os.Stat(testDir); err != nil {
		return nil, fmt.Errorf("test_dir %q not found", testDir)
	}

	exts := stackExtensions[strings.ToLower(stack)]
	if len(exts) == 0 {
		// auto-detect: scan all supported extensions
		exts = []string{".ts", ".py", ".cs", ".java", ".kt", "_test.go"}
	}

	var names []string
	seen := make(map[string]bool)

	err := filepath.Walk(testDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		name := info.Name()
		for _, ext := range exts {
			if !strings.HasSuffix(name, ext) {
				continue
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil // skip unreadable files
			}
			content := string(data)
			var re *regexp.Regexp
			if ext == "_test.go" {
				re = goTestPattern
			} else {
				re = testPatterns[ext]
			}
			if re == nil {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(content, -1) {
				if len(m) > 1 && !seen[m[1]] {
					seen[m[1]] = true
					names = append(names, m[1])
				}
			}
		}
		return nil
	})
	return names, err
}
