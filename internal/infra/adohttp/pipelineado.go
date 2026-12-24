package adohttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// ── Pipelines ─────────────────────────────────────────────────────────────────

// ListPipelines returns all pipeline definitions in a project.
func (c *Client) ListPipelines(ctx context.Context, projectID string) ([]adoops.Pipeline, error) {
	u := pipelineBaseURL(c.org, projectID)
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodePipelineList(resp.Body)
}

// TriggerPipeline starts a new run for the given pipeline and branch.
// params are passed as template variables; an empty map is valid.
func (c *Client) TriggerPipeline(ctx context.Context, projectID string, pipelineID int, branch string, params map[string]string) (adoops.PipelineRun, error) {
	u := pipelineRunsURL(c.org, projectID, pipelineID)
	body := buildTriggerBody(branch, params)
	resp, err := c.post(ctx, u, body)
	if err != nil {
		return adoops.PipelineRun{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.PipelineRun{}, err
	}
	return decodePipelineRun(resp.Body, projectID)
}

// GetPipelineRun returns a specific run by its ID.
func (c *Client) GetPipelineRun(ctx context.Context, projectID string, pipelineID, runID int) (adoops.PipelineRun, error) {
	u := pipelineRunURL(c.org, projectID, pipelineID, runID)
	resp, err := c.get(ctx, u)
	if err != nil {
		return adoops.PipelineRun{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.PipelineRun{}, err
	}
	return decodePipelineRun(resp.Body, projectID)
}

// ListPipelineRuns returns runs for the given pipeline, newest first.
func (c *Client) ListPipelineRuns(ctx context.Context, projectID string, pipelineID int, f adoops.PipelineRunFilter) ([]adoops.PipelineRun, error) {
	u := applyRunFilter(pipelineRunsURL(c.org, projectID, pipelineID), f)
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodePipelineRunList(resp.Body, projectID)
}

// CancelPipelineRun requests cancellation of a running build via the Build API.
// ADO maps pipeline run IDs 1:1 to build IDs so runID is used directly.
func (c *Client) CancelPipelineRun(ctx context.Context, projectID string, runID int) (adoops.PipelineRun, error) {
	u := buildURL(c.org, projectID, runID)
	resp, err := c.patch(ctx, u, map[string]any{"status": "cancelling"})
	if err != nil {
		return adoops.PipelineRun{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adoops.PipelineRun{}, err
	}
	return decodeBuildAsPipelineRun(resp.Body, projectID)
}

// RetryPipeline triggers a new run for the same pipeline on the given branch,
// effectively retrying the last failed/cancelled run.
func (c *Client) RetryPipeline(ctx context.Context, projectID string, pipelineID int, branch string) (adoops.PipelineRun, error) {
	return c.TriggerPipeline(ctx, projectID, pipelineID, branch, nil)
}

// compile-time assertion: Client satisfies adoops.ADOOpsClient.
var _ adoops.ADOOpsClient = (*Client)(nil)

// ── URL helpers ───────────────────────────────────────────────────────────────

func pipelineBaseURL(org, projectID string) string {
	return fmt.Sprintf("%s/%s/%s/_apis/pipelines?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), adoAPIVersion)
}

func pipelineRunsURL(org, projectID string, pipelineID int) string {
	return fmt.Sprintf("%s/%s/%s/_apis/pipelines/%d/runs?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), pipelineID, adoAPIVersion)
}

func pipelineRunURL(org, projectID string, pipelineID, runID int) string {
	return fmt.Sprintf("%s/%s/%s/_apis/pipelines/%d/runs/%d?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), pipelineID, runID, adoAPIVersion)
}

func buildURL(org, projectID string, buildID int) string {
	return fmt.Sprintf("%s/%s/%s/_apis/build/builds/%d?api-version=%s",
		adoBaseURL, url.PathEscape(org), url.PathEscape(projectID), buildID, adoAPIVersion)
}

func applyRunFilter(base string, f adoops.PipelineRunFilter) string {
	u := base
	if f.Top > 0 {
		u += fmt.Sprintf("&$top=%d", f.Top)
	}
	if f.Branch != "" {
		u += "&filterOptions.branch=" + url.QueryEscape(f.Branch)
	}
	if f.ResultFilter != "" {
		u += "&filterOptions.result=" + url.QueryEscape(string(f.ResultFilter))
	}
	if f.StateFilter != "" {
		u += "&filterOptions.state=" + url.QueryEscape(string(f.StateFilter))
	}
	return u
}

func buildTriggerBody(branch string, params map[string]string) map[string]any {
	body := map[string]any{}
	if branch != "" {
		body["resources"] = map[string]any{
			"repositories": map[string]any{
				"self": map[string]any{"refName": "refs/heads/" + branch},
			},
		}
	}
	if len(params) > 0 {
		vars := make(map[string]any, len(params))
		for k, v := range params {
			vars[k] = map[string]any{"value": v}
		}
		body["variables"] = vars
	}
	return body
}

// ── decoders ──────────────────────────────────────────────────────────────────

type adoPipelineDef struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Folder   string `json:"folder"`
	Revision int    `json:"revision"`
}

type adoPipelineListResp struct {
	Value []adoPipelineDef `json:"value"`
}

func decodePipelineList(r io.Reader) ([]adoops.Pipeline, error) {
	var resp adoPipelineListResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode pipeline list: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.Pipeline, len(resp.Value))
	for i, p := range resp.Value {
		out[i] = adoops.Pipeline{ID: p.ID, Name: p.Name, Folder: p.Folder, Revision: p.Revision}
	}
	return out, nil
}

type adoPipelineRun struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// result is absent while in progress
	Result   string `json:"result"`
	Pipeline struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"pipeline"`
	CreatedDate  string `json:"createdDate"`
	FinishedDate string `json:"finishedDate"`
	Links        struct {
		Web struct {
			Href string `json:"href"`
		} `json:"web"`
	} `json:"_links"`
}

type adoPipelineRunListResp struct {
	Value []adoPipelineRun `json:"value"`
}

func decodePipelineRun(r io.Reader, projectID string) (adoops.PipelineRun, error) {
	var run adoPipelineRun
	if err := json.NewDecoder(r).Decode(&run); err != nil {
		return adoops.PipelineRun{}, fmt.Errorf("%w: decode pipeline run: %v", adopr.ErrADORequest, err)
	}
	return mapPipelineRun(run, projectID), nil
}

func decodePipelineRunList(r io.Reader, projectID string) ([]adoops.PipelineRun, error) {
	var resp adoPipelineRunListResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode pipeline run list: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.PipelineRun, len(resp.Value))
	for i, r := range resp.Value {
		out[i] = mapPipelineRun(r, projectID)
	}
	return out, nil
}

func mapPipelineRun(r adoPipelineRun, projectID string) adoops.PipelineRun {
	run := adoops.PipelineRun{
		ID:           r.ID,
		ProjectID:    projectID,
		PipelineID:   r.Pipeline.ID,
		PipelineName: r.Pipeline.Name,
		RunName:      r.Name,
		State:        adoops.PipelineRunState(r.State),
		Result:       adoops.PipelineRunResult(r.Result),
		URL:          r.Links.Web.Href,
	}
	if t, err := time.Parse(time.RFC3339, r.CreatedDate); err == nil {
		run.CreatedDate = t
	}
	if r.FinishedDate != "" {
		if t, err := time.Parse(time.RFC3339, r.FinishedDate); err == nil {
			run.FinishedDate = &t
		}
	}
	return run
}

// adoBuild is the Build API shape used for cancel/status operations.
type adoBuild struct {
	ID         int    `json:"id"`
	Definition struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"definition"`
	BuildNumber string `json:"buildNumber"`
	Status      string `json:"status"`
	Result      string `json:"result"`
	QueueTime   string `json:"queueTime"`
	FinishTime  string `json:"finishTime"`
	Links       struct {
		Web struct {
			Href string `json:"href"`
		} `json:"web"`
	} `json:"_links"`
}

func decodeBuildAsPipelineRun(r io.Reader, projectID string) (adoops.PipelineRun, error) {
	var b adoBuild
	if err := json.NewDecoder(r).Decode(&b); err != nil {
		return adoops.PipelineRun{}, fmt.Errorf("%w: decode build: %v", adopr.ErrADORequest, err)
	}
	run := adoops.PipelineRun{
		ID:           b.ID,
		ProjectID:    projectID,
		PipelineID:   b.Definition.ID,
		PipelineName: b.Definition.Name,
		RunName:      b.BuildNumber,
		State:        adoops.PipelineRunState(b.Status),
		Result:       adoops.PipelineRunResult(b.Result),
		URL:          b.Links.Web.Href,
	}
	if t, err := time.Parse(time.RFC3339, b.QueueTime); err == nil {
		run.CreatedDate = t
	}
	if b.FinishTime != "" {
		if t, err := time.Parse(time.RFC3339, b.FinishTime); err == nil {
			run.FinishedDate = &t
		}
	}
	return run, nil
}
