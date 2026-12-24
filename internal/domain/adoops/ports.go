package adoops

import "context"

// PipelineRunFilter narrows a pipeline run listing. Zero-value fields are ignored.
type PipelineRunFilter struct {
	Top          int
	Branch       string
	ResultFilter PipelineRunResult
	StateFilter  PipelineRunState
}

// ADOOpsClient is the port for ADO board, test-plan, and pipeline operations.
// Implementations live in internal/infra/adohttp/.
// The PAT is always obtained from CredentialStore — never passed as a parameter.
type ADOOpsClient interface {
	// Board
	ListBoardColumns(ctx context.Context, projectID, teamID, boardID string) ([]BoardColumn, error)
	SetBoardColumns(ctx context.Context, projectID, teamID, boardID string, cols []BoardColumn) ([]BoardColumn, error)
	GetBoardFieldMappings(ctx context.Context, projectID, teamID, boardID string) ([]BoardFieldMap, error)

	// Test Plans
	CreateTestPlan(ctx context.Context, projectID, name string) (TestPlan, error)
	ListTestPlans(ctx context.Context, projectID string) ([]TestPlan, error)
	CreateTestRun(ctx context.Context, projectID string, planID int, name string) (TestRun, error)
	UpdateTestRun(ctx context.Context, projectID string, runID int, state TestRunState) (TestRun, error)
	ListTestCases(ctx context.Context, projectID string, planID, suiteID int) ([]TestCase, error)

	// Pipelines
	ListPipelines(ctx context.Context, projectID string) ([]Pipeline, error)
	TriggerPipeline(ctx context.Context, projectID string, pipelineID int, branch string, params map[string]string) (PipelineRun, error)
	GetPipelineRun(ctx context.Context, projectID string, pipelineID, runID int) (PipelineRun, error)
	ListPipelineRuns(ctx context.Context, projectID string, pipelineID int, f PipelineRunFilter) ([]PipelineRun, error)
	CancelPipelineRun(ctx context.Context, projectID string, runID int) (PipelineRun, error)
	RetryPipeline(ctx context.Context, projectID string, pipelineID int, branch string) (PipelineRun, error)
}
