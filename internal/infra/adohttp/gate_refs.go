package adohttp

// gate_refs.go — the commit reads of the security surface gate (CD-SECSURF-FIREBASE-PR-GATE). Read only.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// BranchHead gives the head commit of a branch in the ADO repository. A missing branch is ErrNotFound.
func (c *Client) BranchHead(ctx context.Context, projectID, repoID, branch string) (string, error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return "", err
	}
	name := "refs/heads/" + strings.TrimPrefix(branch, "refs/heads/")
	u := fmt.Sprintf("%s/_apis/git/repositories/%s/refs?filter=%s&api-version=%s",
		c.projectBase(projectID), pathSeg(repoID), url.QueryEscape(strings.TrimPrefix(name, "refs/")), adoAPIVersion)
	resp, err := c.get(ctx, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return "", err
	}
	var body struct {
		Value []struct {
			Name     string `json:"name"`
			ObjectID string `json:"objectId"`
		} `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("%w: decode refs of %s: %v", adopr.ErrADORequest, name, err)
	}
	for _, r := range body.Value { // the filter is a prefix: take the exact name only
		if r.Name == name && r.ObjectID != "" {
			return r.ObjectID, nil
		}
	}
	return "", fmt.Errorf("%w: branch %s", adopr.ErrNotFound, name)
}

// PRCommits gives the current source and target commits and the target branch of a PR.
func (c *Client) PRCommits(ctx context.Context, projectID, repoID string, prID int) (source, target, targetBranch string, err error) {
	if err := validateADOSegments(projectID, repoID); err != nil {
		return "", "", "", err
	}
	resp, err := c.get(ctx, c.prURL(projectID, repoID, strconv.Itoa(prID)))
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return "", "", "", err
	}
	var raw adoPR
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return "", "", "", fmt.Errorf("%w: decode PR %d: %v", adopr.ErrADORequest, prID, err)
	}
	if raw.LastMergeSourceCommit == nil || raw.LastMergeTargetCommit == nil ||
		raw.LastMergeSourceCommit.CommitID == "" || raw.LastMergeTargetCommit.CommitID == "" {
		return "", "", "", fmt.Errorf("%w: PR %d has no source or target commit yet", adopr.ErrADORequest, prID)
	}
	return raw.LastMergeSourceCommit.CommitID, raw.LastMergeTargetCommit.CommitID,
		strings.TrimPrefix(raw.TargetRefName, "refs/heads/"), nil
}
