//go:build smoke

// Package ep042 hosts the EP-042 W2 end-to-end smoke test for the azure-pr-*
// and azure-comment-* tools. It lives in its own directory (rather than the
// conventional internal/infra/httpapi location) because sibling test files in
// httpapi are currently stale against in-flight signature changes and poison
// the shared test binary; isolating here keeps this flow independently runnable
// with: go test -tags smoke ./internal/smoke/ep042/
package ep042

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appadopr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// fakeADOClient is an in-memory adopr.ADOClient used to exercise the handlers
// end-to-end without a live Azure DevOps instance.
type fakeADOClient struct {
	pr      domain.PullRequest
	threads map[int]domain.CommentThread
	nextID  int
}

func newFakeADOClient() *fakeADOClient {
	return &fakeADOClient{threads: map[int]domain.CommentThread{}, nextID: 100}
}

func (f *fakeADOClient) GetPR(context.Context, string, string, int) (domain.PullRequest, error) {
	return f.pr, nil
}

func (f *fakeADOClient) ListPRs(context.Context, string, string, domain.PRFilter) ([]domain.PullRequest, error) {
	return []domain.PullRequest{f.pr}, nil
}

func (f *fakeADOClient) CreatePR(_ context.Context, req domain.CreatePRRequest) (domain.PullRequest, error) {
	f.pr = domain.PullRequest{
		ID:           42,
		RepositoryID: req.RepositoryID,
		ProjectID:    req.ProjectID,
		Title:        req.Title,
		Status:       domain.PRStatusActive,
		SourceBranch: req.SourceBranch,
		TargetBranch: req.TargetBranch,
	}
	return f.pr, nil
}

func (f *fakeADOClient) UpdatePR(_ context.Context, req domain.UpdatePRRequest) (domain.PullRequest, error) {
	if req.Title != nil {
		f.pr.Title = *req.Title
	}
	if req.Status != "" {
		f.pr.Status = req.Status
	}
	return f.pr, nil
}

func (f *fakeADOClient) SetVote(context.Context, string, string, int, string, domain.ReviewVote) error {
	return nil
}

func (f *fakeADOClient) AddThread(_ context.Context, _, _ string, _ int, content string) (domain.CommentThread, error) {
	f.nextID++
	t := domain.CommentThread{
		ID:       f.nextID,
		Status:   domain.CommentStatusActive,
		Comments: []domain.Comment{{ID: 1, Content: content}},
	}
	f.threads[t.ID] = t
	return t, nil
}

func (f *fakeADOClient) ListThreads(context.Context, string, string, int) ([]domain.CommentThread, error) {
	out := make([]domain.CommentThread, 0, len(f.threads))
	for _, t := range f.threads {
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeADOClient) SetThreadStatus(_ context.Context, _, _ string, _, threadID int, status domain.CommentStatus) (domain.CommentThread, error) {
	t := f.threads[threadID]
	t.Status = status
	f.threads[threadID] = t
	return t, nil
}

func (f *fakeADOClient) DeleteComment(_ context.Context, _, _ string, _, threadID, _ int) error {
	delete(f.threads, threadID)
	return nil
}

func (f *fakeADOClient) CompletePR(context.Context, string, string, int, domain.MergeOptions) (domain.PullRequest, error) {
	f.pr.Status = domain.PRStatusCompleted
	return f.pr, nil
}

func (f *fakeADOClient) AbandonPR(context.Context, string, string, int) (domain.PullRequest, error) {
	f.pr.Status = domain.PRStatusAbandoned
	return f.pr, nil
}

var _ domain.ADOClient = (*fakeADOClient)(nil)

func newSrv(client domain.ADOClient) *httptest.Server {
	mux := http.NewServeMux()
	httpapi.NewAzurePRHandlers(appadopr.NewPRService(client)).Register(mux)
	httpapi.NewAzureCommentHandlers(appadopr.NewCommentService(client)).Register(mux)
	return httptest.NewServer(mux)
}

func post(t *testing.T, url string, body any) map[string]any {
	t.Helper()
	buf, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s: status %d", url, resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return out
}

// TestEP042_PRCommentLifecycle covers AC#5: create PR → comment → resolve → merge.
func TestEP042_PRCommentLifecycle(t *testing.T) {
	srv := newSrv(newFakeADOClient())
	defer srv.Close()

	repo := map[string]any{"project_id": "IA", "repository_id": "ukar"}

	created := post(t, srv.URL+"/tools/azure-pr-create", with(repo, map[string]any{
		"title": "feat: CD-334", "source_branch": "ukar/CD-334", "target_branch": "dev_spike",
	}))
	prID := int(created["ID"].(float64))
	if prID != 42 {
		t.Fatalf("expected PR ID 42, got %d", prID)
	}

	thread := post(t, srv.URL+"/tools/azure-comment-add", with(repo, map[string]any{
		"pr_id": prID, "content": "please rebase",
	}))
	threadID := int(thread["ID"].(float64))

	resolved := post(t, srv.URL+"/tools/azure-comment-resolve", with(repo, map[string]any{
		"pr_id": prID, "thread_id": threadID, "status": "fixed",
	}))
	if resolved["Status"] != "fixed" {
		t.Fatalf("expected thread status fixed, got %v", resolved["Status"])
	}

	merged := post(t, srv.URL+"/tools/azure-pr-merge", with(repo, map[string]any{
		"pr_id": prID, "merge_strategy": "squash",
	}))
	if merged["Status"] != "completed" {
		t.Fatalf("expected PR status completed, got %v", merged["Status"])
	}
}

// TestEP042_ValidationRejectsBadInput verifies the HTTP boundary rejects a
// request missing required fields with 400 (OWASP input validation).
func TestEP042_ValidationRejectsBadInput(t *testing.T) {
	srv := newSrv(newFakeADOClient())
	defer srv.Close()

	buf, _ := json.Marshal(map[string]any{"title": "no repo"})
	resp, err := http.Post(srv.URL+"/tools/azure-pr-create", "application/json", bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing repo, got %d", resp.StatusCode)
	}
}

func with(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
