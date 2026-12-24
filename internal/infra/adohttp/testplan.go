package adohttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// ── Test Plans ────────────────────────────────────────────────────────────────

// CreateTestPlan creates a new test plan in the given project.
func (c *Client) CreateTestPlan(ctx context.Context, projectID, name string) (adoops.TestPlan, error) {
	u := testplanURL(c.org, projectID, "plans")
	resp, err := c.post(ctx, u, map[string]any{"name": name})
	if err != nil {
		return adoops.TestPlan{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.TestPlan{}, err
	}
	return decodeTestPlan(resp.Body)
}

// ListTestPlans returns all test plans for a project.
func (c *Client) ListTestPlans(ctx context.Context, projectID string) ([]adoops.TestPlan, error) {
	u := testplanURL(c.org, projectID, "plans")
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeTestPlanList(resp.Body)
}

// CreateTestRun creates a new test run under a plan.
func (c *Client) CreateTestRun(ctx context.Context, projectID string, planID int, name string) (adoops.TestRun, error) {
	u := testRunBaseURL(c.org, projectID)
	body := map[string]any{
		"name": name,
		"plan": map[string]any{"id": planID},
	}
	resp, err := c.post(ctx, u, body)
	if err != nil {
		return adoops.TestRun{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.TestRun{}, err
	}
	return decodeTestRun(resp.Body)
}

// UpdateTestRun transitions a test run to a new state.
func (c *Client) UpdateTestRun(ctx context.Context, projectID string, runID int, state adoops.TestRunState) (adoops.TestRun, error) {
	u := testRunURL(c.org, projectID, runID)
	resp, err := c.patch(ctx, u, map[string]any{"state": string(state)})
	if err != nil {
		return adoops.TestRun{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.TestRun{}, err
	}
	return decodeTestRun(resp.Body)
}

// ListTestCases returns the test cases within a plan/suite.
func (c *Client) ListTestCases(ctx context.Context, projectID string, planID, suiteID int) ([]adoops.TestCase, error) {
	u := testCaseURL(c.org, projectID, planID, suiteID)
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeTestCaseList(resp.Body)
}

// ── URL helpers ───────────────────────────────────────────────────────────────

func testplanURL(org, projectID, resource string) string {
	return fmt.Sprintf("%s/%s/%s/_apis/testplan/%s?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), resource, adoAPIVersion)
}

func testRunBaseURL(org, projectID string) string {
	return fmt.Sprintf("%s/%s/%s/_apis/test/runs?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), adoAPIVersion)
}

func testRunURL(org, projectID string, runID int) string {
	return fmt.Sprintf("%s/%s/%s/_apis/test/runs/%d?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), runID, adoAPIVersion)
}

func testCaseURL(org, projectID string, planID, suiteID int) string {
	return fmt.Sprintf("%s/%s/%s/_apis/testplan/plans/%d/suites/%d/testcase?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), planID, suiteID, adoAPIVersion)
}

// ── decoders ──────────────────────────────────────────────────────────────────

type adoTestPlan struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	AreaPath  string `json:"areaPath"`
	Iteration string `json:"iteration"`
	State     string `json:"state"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

type adoTestPlanListResp struct {
	Value []adoTestPlan `json:"value"`
}

func decodeTestPlan(r io.Reader) (adoops.TestPlan, error) {
	var p adoTestPlan
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return adoops.TestPlan{}, fmt.Errorf("%w: decode test plan: %v", adopr.ErrADORequest, err)
	}
	return mapTestPlan(p), nil
}

func decodeTestPlanList(r io.Reader) ([]adoops.TestPlan, error) {
	var resp adoTestPlanListResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode test plan list: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.TestPlan, len(resp.Value))
	for i, p := range resp.Value {
		out[i] = mapTestPlan(p)
	}
	return out, nil
}

func mapTestPlan(p adoTestPlan) adoops.TestPlan {
	tp := adoops.TestPlan{
		ID:        p.ID,
		Name:      p.Name,
		AreaPath:  p.AreaPath,
		Iteration: p.Iteration,
		State:     p.State,
	}
	if t, err := time.Parse(time.RFC3339, p.StartDate); err == nil {
		tp.StartDate = &t
	}
	if t, err := time.Parse(time.RFC3339, p.EndDate); err == nil {
		tp.EndDate = &t
	}
	return tp
}

type adoTestRun struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	TotalTests  int    `json:"totalTests"`
	PassedTests int    `json:"passedTests"`
	FailedTests int    `json:"notApplicableTests"` // ADO field name
	Plan        struct {
		ID int `json:"id"`
	} `json:"plan"`
	StartedDate   string `json:"startedDate"`
	CompletedDate string `json:"completedDate"`
}

func decodeTestRun(r io.Reader) (adoops.TestRun, error) {
	var tr adoTestRun
	if err := json.NewDecoder(r).Decode(&tr); err != nil {
		return adoops.TestRun{}, fmt.Errorf("%w: decode test run: %v", adopr.ErrADORequest, err)
	}
	return mapTestRun(tr), nil
}

func mapTestRun(tr adoTestRun) adoops.TestRun {
	run := adoops.TestRun{
		ID:          tr.ID,
		Name:        tr.Name,
		State:       adoops.TestRunState(tr.State),
		TotalTests:  tr.TotalTests,
		PassedTests: tr.PassedTests,
		FailedTests: tr.FailedTests,
		PlanID:      tr.Plan.ID,
	}
	if t, err := time.Parse(time.RFC3339, tr.StartedDate); err == nil {
		run.StartedDate = &t
	}
	if t, err := time.Parse(time.RFC3339, tr.CompletedDate); err == nil {
		run.CompletedDate = &t
	}
	return run
}

type adoTestCase struct {
	WorkItem struct {
		ID    int    `json:"id"`
		Title string `json:"name"`
	} `json:"workItem"`
	PointAssignments []struct {
		ID         int    `json:"id"`
		AssignedTo struct {
			DisplayName string `json:"displayName"`
		} `json:"assignedTo"`
	} `json:"pointAssignments"`
}

type adoTestCaseListResp struct {
	Value []adoTestCase `json:"value"`
	Count int           `json:"count"`
}

func decodeTestCaseList(r io.Reader) ([]adoops.TestCase, error) {
	var resp adoTestCaseListResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode test case list: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.TestCase, len(resp.Value))
	for i, tc := range resp.Value {
		out[i] = adoops.TestCase{
			ID:    tc.WorkItem.ID,
			Title: tc.WorkItem.Title,
		}
		if len(tc.PointAssignments) > 0 {
			out[i].AssignedTo = tc.PointAssignments[0].AssignedTo.DisplayName
		}
	}
	_ = strconv.Itoa // keep import used
	return out, nil
}
