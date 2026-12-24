// Package adohttp implements the adopr.ADOClient port via the Azure DevOps REST API.
//
// Security invariants (OWASP A02 / NIST SP 800-63B):
//   - PAT is read at call time from CredentialStore and is never cached, logged, or included in errors.
//   - Authorization header is built in-memory and not referenced after the HTTP call completes.
//   - Error messages reference only HTTP status codes and sanitised response bodies.
package adohttp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	azurecred "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)


const (
	adoAPIVersion = "7.1"
	adoBaseURL    = "https://dev.azure.com"
	httpTimeout   = 20 * time.Second
)

// Client implements adopr.ADOClient via the Azure DevOps REST API.
// The PAT is resolved per-call from CredentialStore and is never held in memory
// beyond the duration of a single HTTP request.
type Client struct {
	org   string
	store azurecred.CredentialStore
	http  *http.Client
}

// New constructs a Client for the given ADO organisation.
func New(org string, store azurecred.CredentialStore) *Client {
	return &Client{
		org:   org,
		store: store,
		http:  &http.Client{Timeout: httpTimeout},
	}
}

// validateADOSegments rejects empty path segments before URL construction (OWASP A03).
func validateADOSegments(segments ...string) error {
	for _, s := range segments {
		if s == "" {
			return fmt.Errorf("%w: path segment must not be empty", adopr.ErrADORequest)
		}
	}
	return nil
}

// pathSeg percent-encodes a single URL path segment, preventing path traversal.
func pathSeg(s string) string { return url.PathEscape(s) }


// GetPR fetches a single pull request by numeric ID.
func (c *Client) GetPR(ctx context.Context, projectID, repoID string, prID int) (adopr.PullRequest, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return adopr.PullRequest{}, err
	}
	url := c.prURL(projectID, repoID, strconv.Itoa(prID))
	resp, err := c.get(ctx, url)
	if err != nil {
		return adopr.PullRequest{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.PullRequest{}, err
	}
	return decodeOnePR(resp.Body)
}

// ListPRs fetches pull requests matching the filter from ADO.
func (c *Client) ListPRs(ctx context.Context, projectID, repoID string, f adopr.PRFilter) ([]adopr.PullRequest, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return nil, err
	}
	url := applyFilter(c.prURL(projectID, repoID, ""), f)
	resp, err := c.get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodePRList(resp.Body)
}

// CreatePR opens a new pull request in ADO.
func (c *Client) CreatePR(ctx context.Context, req adopr.CreatePRRequest) (adopr.PullRequest, error) {
	if err := validateADOSegments(req.ProjectID, req.RepositoryID); err != nil {
		return adopr.PullRequest{}, err
	}
	url := c.prURL(req.ProjectID, req.RepositoryID, "")
	resp, err := c.post(ctx, url, buildCreateBody(req))
	if err != nil {
		return adopr.PullRequest{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.PullRequest{}, err
	}
	return decodeOnePR(resp.Body)
}


// SetVote records a reviewer's approval vote on a pull request.
func (c *Client) SetVote(ctx context.Context, projectID, repoID string, prID int, reviewerID string, vote adopr.ReviewVote) error {
	if err := validateADOSegments(projectID, repoID, reviewerID); err != nil {
		return err
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/git/repositories/%s/pullrequests/%d/reviewers/%s?api-version=%s",
		adoBaseURL, pathSeg(c.org), pathSeg(projectID), pathSeg(repoID), prID, pathSeg(reviewerID), adoAPIVersion)
	resp, err := c.put(ctx, url, map[string]any{"vote": int(vote)})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.checkStatus(resp)
}

// AddThread adds a new comment thread to a pull request.
func (c *Client) AddThread(ctx context.Context, projectID, repoID string, prID int, content string) (adopr.CommentThread, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return adopr.CommentThread{}, err
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/git/repositories/%s/pullrequests/%d/threads?api-version=%s",
		adoBaseURL, pathSeg(c.org), pathSeg(projectID), pathSeg(repoID), prID, adoAPIVersion)
	body := map[string]any{
		"comments": []map[string]any{
			{"parentCommentId": 0, "content": content, "commentType": 1},
		},
		"status": 1,
	}
	resp, err := c.post(ctx, url, body)
	if err != nil {
		return adopr.CommentThread{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.CommentThread{}, err
	}
	return decodeThread(resp.Body)
}

// UpdatePR updates mutable fields of an existing pull request. Only the fields
// supplied in req are sent to ADO; absent fields are left unchanged.
func (c *Client) UpdatePR(ctx context.Context, req adopr.UpdatePRRequest) (adopr.PullRequest, error) {
	if err := validateADOSegments(req.ProjectID, req.RepositoryID); err != nil {
		return adopr.PullRequest{}, err
	}
	url := c.prURL(req.ProjectID, req.RepositoryID, strconv.Itoa(req.PRID))
	body := map[string]any{}
	if req.Title != nil {
		body["title"] = *req.Title
	}
	if req.Description != nil {
		body["description"] = *req.Description
	}
	if req.IsDraft != nil {
		body["isDraft"] = *req.IsDraft
	}
	if req.Status != "" {
		body["status"] = string(req.Status)
	}
	resp, err := c.patch(ctx, url, body)
	if err != nil {
		return adopr.PullRequest{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.PullRequest{}, err
	}
	return decodeOnePR(resp.Body)
}

// ListThreads returns all comment threads on a pull request.
func (c *Client) ListThreads(ctx context.Context, projectID, repoID string, prID int) ([]adopr.CommentThread, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, c.threadURL(projectID, repoID, prID, 0))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeThreadList(resp.Body)
}

// SetThreadStatus updates the resolution status of a comment thread.
func (c *Client) SetThreadStatus(ctx context.Context, projectID, repoID string, prID, threadID int, status adopr.CommentStatus) (adopr.CommentThread, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return adopr.CommentThread{}, err
	}
	resp, err := c.patch(ctx, c.threadURL(projectID, repoID, prID, threadID),
		map[string]any{"status": adoThreadStatus(status)})
	if err != nil {
		return adopr.CommentThread{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.CommentThread{}, err
	}
	return decodeThread(resp.Body)
}

// DeleteComment removes a single comment from a thread.
func (c *Client) DeleteComment(ctx context.Context, projectID, repoID string, prID, threadID, commentID int) error {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return err
	}
	url := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d/threads/%d/comments/%d?api-version=%s",
		c.projectBase(projectID), pathSeg(repoID), prID, threadID, commentID, adoAPIVersion)
	resp, err := c.delete(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.checkStatus(resp)
}

// fetchSourceCommitID fetches the raw PR and returns lastMergeSourceCommit.commitId,
// which ADO requires in the completion PATCH to prevent HTTP 400.
func (c *Client) fetchSourceCommitID(ctx context.Context, projectID, repoID string, prID int) (string, error) {
	u := c.prURL(projectID, repoID, strconv.Itoa(prID))
	resp, err := c.get(ctx, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return "", err
	}
	var raw adoPR
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return "", fmt.Errorf("%w: decode PR for completion: %v", adopr.ErrADORequest, err)
	}
	if raw.LastMergeSourceCommit == nil {
		return "", nil
	}
	return raw.LastMergeSourceCommit.CommitID, nil
}

// CompletePR merges a pull request according to opts.
func (c *Client) CompletePR(ctx context.Context, projectID, repoID string, prID int, opts adopr.MergeOptions) (adopr.PullRequest, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return adopr.PullRequest{}, err
	}
	sourceCommitID := opts.SourceCommit // the commit the gate judged (CD-SECSURF-FIREBASE-PR-GATE)
	if sourceCommitID == "" {
		var err error
		if sourceCommitID, err = c.fetchSourceCommitID(ctx, projectID, repoID, prID); err != nil {
			return adopr.PullRequest{}, err
		}
	}
	u := c.prURL(projectID, repoID, strconv.Itoa(prID))
	completion := map[string]any{"deleteSourceBranch": opts.DeleteSourceBranch}
	if opts.Strategy != "" {
		completion["mergeStrategy"] = string(opts.Strategy)
	}
	if opts.CommitMessage != "" {
		completion["mergeCommitMessage"] = opts.CommitMessage
	}
	body := map[string]any{"status": "completed", "completionOptions": completion}
	if sourceCommitID != "" {
		body["lastMergeSourceCommit"] = map[string]string{"commitId": sourceCommitID}
	}
	resp, err := c.patch(ctx, u, body)
	if err != nil {
		return adopr.PullRequest{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.PullRequest{}, err
	}
	return decodeOnePR(resp.Body)
}

// AbandonPR closes a pull request without merging.
func (c *Client) AbandonPR(ctx context.Context, projectID, repoID string, prID int) (adopr.PullRequest, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return adopr.PullRequest{}, err
	}
	return c.updateStatus(ctx, projectID, repoID, prID, "abandoned", "")
}

// ── internal helpers ──────────────────────────────────────────────────────────

func (c *Client) prURL(projectID, repoID, suffix string) string {
	base := fmt.Sprintf("%s/%s/%s/_apis/git/repositories/%s/pullrequests",
		adoBaseURL, pathSeg(c.org), pathSeg(projectID), pathSeg(repoID))
	if suffix != "" {
		return base + "/" + suffix + "?api-version=" + adoAPIVersion
	}
	return base + "?api-version=" + adoAPIVersion
}


// projectBase returns the org/project URL prefix with path-escaped segments.
func (c *Client) projectBase(projectID string) string {
	return fmt.Sprintf("%s/%s/%s", adoBaseURL, pathSeg(c.org), pathSeg(projectID))
}

// threadURL builds the threads collection URL (threadID==0) or a single-thread
// URL (threadID>0) for a pull request.
func (c *Client) threadURL(projectID, repoID string, prID, threadID int) string {
	base := fmt.Sprintf("%s/_apis/git/repositories/%s/pullrequests/%d/threads",
		c.projectBase(projectID), pathSeg(repoID), prID)
	if threadID > 0 {
		return fmt.Sprintf("%s/%d?api-version=%s", base, threadID, adoAPIVersion)
	}
	return base + "?api-version=" + adoAPIVersion
}


// adoThreadStatus maps a domain CommentStatus to the ADO REST status string.
func adoThreadStatus(s adopr.CommentStatus) string {
	switch s {
	case adopr.CommentStatusFixed:
		return "fixed"
	case adopr.CommentStatusWontFix:
		return "wontFix"
	case adopr.CommentStatusClosed:
		return "closed"
	case adopr.CommentStatusByDesign:
		return "byDesign"
	case adopr.CommentStatusPending:
		return "pending"
	default:
		return "active"
	}
}

// authHeader builds a Basic auth value from the stored PAT without logging it.
func (c *Client) authHeader() (string, error) {
	pat, err := c.store.Get(azurecred.Account(azurecred.CredentialTypePAT, c.org))
	if err != nil {
		if errors.Is(err, azurecred.ErrStoreNotFound) {
			return "", fmt.Errorf("%w: no PAT configured for org %s — check Settings → Credentials",
				adopr.ErrUnauthorized, c.org)
		}
		return "", fmt.Errorf("reading credential: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	return "Basic " + encoded, nil
}

func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build GET: %v", adopr.ErrADORequest, err)
	}
	return c.do(req)
}

func (c *Client) post(ctx context.Context, url string, body any) (*http.Response, error) {
	return c.doWithBody(ctx, http.MethodPost, url, body)
}

func (c *Client) put(ctx context.Context, url string, body any) (*http.Response, error) {
	return c.doWithBody(ctx, http.MethodPut, url, body)
}

func (c *Client) patch(ctx context.Context, url string, body any) (*http.Response, error) {
	return c.doWithBody(ctx, http.MethodPatch, url, body)
}

func (c *Client) delete(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build DELETE: %v", adopr.ErrADORequest, err)
	}
	return c.do(req)
}

func (c *Client) doWithBody(ctx context.Context, method, url string, body any) (*http.Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal body: %v", adopr.ErrADORequest, err)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(string(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: build %s: %v", adopr.ErrADORequest, method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	auth, err := c.authHeader()
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", adopr.ErrADORequest, err)
	}
	return resp, nil
}

func (c *Client) checkStatus(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: HTTP %d", adopr.ErrUnauthorized, resp.StatusCode)
	case http.StatusNotFound:
		return adopr.ErrNotFound
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%w: HTTP %d: %s", adopr.ErrADORequest, resp.StatusCode, sanitise(body))
	}
}

func (c *Client) updateStatus(ctx context.Context, projectID, repoID string, prID int, status, mergeMsg string) (adopr.PullRequest, error) {
	url := c.prURL(projectID, repoID, strconv.Itoa(prID))
	body := map[string]any{"status": status}
	if mergeMsg != "" {
		body["completionOptions"] = map[string]any{"mergeCommitMessage": mergeMsg}
	}
	resp, err := c.patch(ctx, url, body)
	if err != nil {
		return adopr.PullRequest{}, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return adopr.PullRequest{}, err
	}
	return decodeOnePR(resp.Body)
}

// applyFilter appends ADO search criteria query parameters to a base URL.
// Uses url.Values to prevent query parameter injection (OWASP A03).
func applyFilter(base string, f adopr.PRFilter) string {
	q := url.Values{}
	if f.Status != "" {
		q.Set("searchCriteria.status", string(f.Status))
	}
	if f.SourceBranch != "" {
		q.Set("searchCriteria.sourceRefName", "refs/heads/"+f.SourceBranch)
	}
	if f.TargetBranch != "" {
		q.Set("searchCriteria.targetRefName", "refs/heads/"+f.TargetBranch)
	}
	if f.AuthorID != "" {
		q.Set("searchCriteria.creatorId", f.AuthorID)
	}
	if f.ReviewerID != "" {
		q.Set("searchCriteria.reviewerId", f.ReviewerID)
	}
	if f.Top > 0 {
		q.Set("$top", strconv.Itoa(f.Top))
	}
	if f.Skip > 0 {
		q.Set("$skip", strconv.Itoa(f.Skip))
	}
	if len(q) == 0 {
		return base
	}
	return base + "&" + q.Encode()
}


// buildCreateBody maps a CreatePRRequest to the ADO REST API body shape.
func buildCreateBody(req adopr.CreatePRRequest) map[string]any {
	reviewers := make([]map[string]any, len(req.ReviewerIDs))
	for i, id := range req.ReviewerIDs {
		reviewers[i] = map[string]any{"id": id}
	}
	return map[string]any{
		"title":         req.Title,
		"description":   req.Description,
		"sourceRefName": "refs/heads/" + req.SourceBranch,
		"targetRefName": "refs/heads/" + req.TargetBranch,
		"isDraft":       req.IsDraft,
		"reviewers":     reviewers,
	}
}

// sanitise truncates an ADO error body for safe inclusion in error messages.
func sanitise(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 256 {
		return s[:256] + "..."
	}
	return s
}

// compile-time assertion: Client satisfies adopr.ADOClient.
var _ adopr.ADOClient = (*Client)(nil)
