// Package adoops contains the Azure DevOps Operations domain:
// boards, test plans, and pipeline runs (EP-042 W3).
package adoops

import "time"

// BoardColumn is one column on an ADO Agile/Scrum board.
type BoardColumn struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	ColumnType    string            `json:"column_type"` // incoming | inProgress | outgoing
	IsSplit       bool              `json:"is_split"`
	ItemLimit     int               `json:"item_limit"`
	StateMappings map[string]string `json:"state_mappings"` // workItemType → state name
}

// BoardFieldMap holds a card-colour / swimlane field mapping rule.
type BoardFieldMap struct {
	Field  string            `json:"field"`
	Values map[string]string `json:"values"`
}

// TestPlan is an ADO test plan aggregate.
type TestPlan struct {
	ID          int        `json:"id"`
	ProjectID   string     `json:"project_id"`
	Name        string     `json:"name"`
	AreaPath    string     `json:"area_path"`
	Iteration   string     `json:"iteration"`
	State       string     `json:"state"`
	Description string     `json:"description"`
	StartDate   *time.Time `json:"start_date"`
	EndDate     *time.Time `json:"end_date"`
}

// TestRun is one execution of a TestPlan.
type TestRun struct {
	ID            int          `json:"id"`
	ProjectID     string       `json:"project_id"`
	PlanID        int          `json:"plan_id"`
	Name          string       `json:"name"`
	State         TestRunState `json:"state"`
	TotalTests    int          `json:"total_tests"`
	PassedTests   int          `json:"passed_tests"`
	FailedTests   int          `json:"failed_tests"`
	StartedDate   *time.Time   `json:"started_date"`
	CompletedDate *time.Time   `json:"completed_date"`
}

// TestRunState is the lifecycle state of a TestRun.
type TestRunState string

const (
	TestRunStateNotStarted TestRunState = "notStarted"
	TestRunStateInProgress TestRunState = "inProgress"
	TestRunStateCompleted  TestRunState = "completed"
	TestRunStateAborted    TestRunState = "aborted"
)

// TestCase is a work item linked to a test suite.
type TestCase struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Priority   int    `json:"priority"`
	State      string `json:"state"`
	SuiteID    int    `json:"suite_id"`
	AssignedTo string `json:"assigned_to"`
}

// Pipeline is an ADO pipeline definition.
type Pipeline struct {
	ID        int    `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Folder    string `json:"folder"`
	Revision  int    `json:"revision"`
}

// PipelineRun is a single ADO pipeline execution.
type PipelineRun struct {
	ID           int               `json:"id"`
	ProjectID    string            `json:"project_id"`
	PipelineID   int               `json:"pipeline_id"`
	PipelineName string            `json:"pipeline_name"`
	RunName      string            `json:"run_name"`
	State        PipelineRunState  `json:"state"`
	Result       PipelineRunResult `json:"result"`
	CreatedDate  time.Time         `json:"created_date"`
	FinishedDate *time.Time        `json:"finished_date"`
	URL          string            `json:"url"`
}

// PipelineRunState is the lifecycle of a run.
type PipelineRunState string

const (
	PipelineRunStateUnknown    PipelineRunState = "unknown"
	PipelineRunStateInProgress PipelineRunState = "inProgress"
	PipelineRunStateCanceling  PipelineRunState = "canceling"
	PipelineRunStateCompleted  PipelineRunState = "completed"
)

// PipelineRunResult is the outcome of a completed run.
type PipelineRunResult string

const (
	PipelineRunResultUnknown   PipelineRunResult = "unknown"
	PipelineRunResultSucceeded PipelineRunResult = "succeeded"
	PipelineRunResultFailed    PipelineRunResult = "failed"
	PipelineRunResultCanceled  PipelineRunResult = "canceled"
)
