package rbacinfra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"gopkg.in/yaml.v3"
)

const (
	adoOrg     = "example-org"
	adoProject = "IA"
	adoRepo    = "AI-Tools-Policies"
	policyPath = "/Ukar-MCP-Policies/rbac-policy.yaml"
	adoAPIVer  = "7.1"

	maxBodySnippet = 256
)

// httpDoer abstracts *http.Client for testability.
type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// FilePolicyStore implements rbac.PolicyStore.
// Reads policy from RBAC_POLICY_PATH (filesystem) or fetches from ADO Git.
// Writes cache with 0600 permissions. PAT masked in all error paths.
type FilePolicyStore struct {
	pat        string // from AZURE_DEVOPS_PAT — never logged
	policyPath string // from RBAC_POLICY_PATH
	client     httpDoer
}

// NewFilePolicyStore constructs the store.
// Fails fast if AZURE_DEVOPS_PAT is unset (required for Update + remote fetch).
// RBAC_POLICY_PATH is optional — falls back to ADO remote when absent.
func NewFilePolicyStore(client httpDoer) (*FilePolicyStore, error) {
	pat := os.Getenv("AZURE_DEVOPS_PAT")
	if pat == "" {
		return nil, fmt.Errorf("rbacinfra: AZURE_DEVOPS_PAT is not set; configure it before enabling RBAC")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &FilePolicyStore{
		pat:        pat,
		policyPath: os.Getenv("RBAC_POLICY_PATH"),
		client:     client,
	}, nil
}

// maskPAT replaces raw PAT and its base64 form in s with "***".
func (s *FilePolicyStore) maskPAT(str string) string {
	if s.pat == "" {
		return str
	}
	str = strings.ReplaceAll(str, s.pat, "***")
	encoded := base64.StdEncoding.EncodeToString([]byte(":" + s.pat))
	return strings.ReplaceAll(str, encoded, "***")
}

// FetchPolicy returns the RBAC policy.
// If RBAC_POLICY_PATH is set, reads from filesystem.
// Otherwise fetches from ADO Git API.
func (s *FilePolicyStore) FetchPolicy() (rbac.RbacPolicy, error) {
	if s.policyPath != "" {
		return s.readFromFile(s.policyPath)
	}
	return s.fetchFromADO()
}

func (s *FilePolicyStore) readFromFile(path string) (rbac.RbacPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: read policy file: %w", err)
	}
	return parseYAMLPolicy(data)
}

func (s *FilePolicyStore) fetchFromADO() (rbac.RbacPolicy, error) {
	url := fmt.Sprintf(
		"https://dev.azure.com/%s/%s/_apis/git/repositories/%s/items?path=%s&includeContent=true&versionDescriptor.version=main&api-version=%s",
		adoOrg, adoProject, adoRepo, policyPath, adoAPIVer,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: build ADO request: %w", err)
	}
	req.Header.Set("Authorization",
		"Basic "+base64.StdEncoding.EncodeToString([]byte(":"+s.pat)))

	resp, err := s.client.Do(req)
	if err != nil {
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: ADO request failed: %s", s.maskPAT(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet))
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: ADO returned HTTP %d: %s",
			resp.StatusCode, s.maskPAT(string(snippet)))
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: read ADO response body: %w", err)
	}
	return parseYAMLPolicy(data)
}

// Update creates a PR via ADO REST with newContent as the policy YAML.
// PAT is masked in all error paths.
func (s *FilePolicyStore) Update(newContent, description string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Get current HEAD commitId on main.
	commitID, err := s.getHeadCommitID(ctx)
	if err != nil {
		return "", 0, err
	}

	// 2. Create feature branch.
	branchName := fmt.Sprintf("rbac-update/%d", time.Now().UnixMilli())
	if err := s.createBranch(ctx, branchName, commitID); err != nil {
		return "", 0, err
	}

	// 3. Commit newContent to the branch.
	if err := s.pushCommit(ctx, branchName, commitID, newContent); err != nil {
		return "", 0, err
	}

	// 4. Open PR.
	prURL, prID, err := s.createPR(ctx, branchName, description)
	if err != nil {
		return "", 0, err
	}
	return prURL, prID, nil
}

func (s *FilePolicyStore) authHeader() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(":"+s.pat))
}

func (s *FilePolicyStore) adoPost(ctx context.Context, path string, body any) (*http.Response, error) {
	url := fmt.Sprintf("https://dev.azure.com/%s/%s/_apis/%s?api-version=%s",
		adoOrg, adoProject, path, adoAPIVer)
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("rbacinfra: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("rbacinfra: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", s.authHeader())
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rbacinfra: %s: %s", path, s.maskPAT(err.Error()))
	}
	return resp, nil
}

func (s *FilePolicyStore) adoGet(ctx context.Context, path string) (*http.Response, error) {
	url := fmt.Sprintf("https://dev.azure.com/%s/%s/_apis/%s?api-version=%s",
		adoOrg, adoProject, path, adoAPIVer)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("rbacinfra: build GET request: %w", err)
	}
	req.Header.Set("Authorization", s.authHeader())
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rbacinfra: GET %s: %s", path, s.maskPAT(err.Error()))
	}
	return resp, nil
}

func (s *FilePolicyStore) getHeadCommitID(ctx context.Context) (string, error) {
	path := fmt.Sprintf("git/repositories/%s/refs?filter=heads/main", adoRepo)
	resp, err := s.adoGet(ctx, path)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet))
		return "", fmt.Errorf("rbacinfra: get refs HTTP %d: %s", resp.StatusCode, s.maskPAT(string(snippet)))
	}
	var result struct {
		Value []struct {
			ObjectID string `json:"objectId"`
		} `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("rbacinfra: decode refs: %w", err)
	}
	if len(result.Value) == 0 {
		return "", fmt.Errorf("rbacinfra: main branch ref not found")
	}
	return result.Value[0].ObjectID, nil
}

func (s *FilePolicyStore) createBranch(ctx context.Context, name, oldObjectID string) error {
	payload := []map[string]string{{
		"name":        "refs/heads/" + name,
		"newObjectId": oldObjectID,
		"oldObjectId": "0000000000000000000000000000000000000000",
	}}
	path := fmt.Sprintf("git/repositories/%s/refs", adoRepo)
	resp, err := s.adoPost(ctx, path, payload)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet))
		return fmt.Errorf("rbacinfra: create branch HTTP %d: %s", resp.StatusCode, s.maskPAT(string(snippet)))
	}
	return nil
}

func (s *FilePolicyStore) pushCommit(ctx context.Context, branch, parentCommitID, content string) error {
	payload := map[string]any{
		"refUpdates": []map[string]string{{
			"name":        "refs/heads/" + branch,
			"oldObjectId": parentCommitID,
		}},
		"commits": []map[string]any{{
			"comment": "rbac: update policy via ukar-core",
			"changes": []map[string]any{{
				"changeType": "edit",
				"item":       map[string]string{"path": policyPath},
				"newContent": map[string]string{
					"content":     base64.StdEncoding.EncodeToString([]byte(content)),
					"contentType": "base64encoded",
				},
			}},
		}},
	}
	path := fmt.Sprintf("git/repositories/%s/pushes", adoRepo)
	resp, err := s.adoPost(ctx, path, payload)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet))
		return fmt.Errorf("rbacinfra: push commit HTTP %d: %s", resp.StatusCode, s.maskPAT(string(snippet)))
	}
	return nil
}

func (s *FilePolicyStore) createPR(ctx context.Context, sourceBranch, description string) (string, int, error) {
	payload := map[string]any{
		"title":         "rbac: policy update via ukar-core",
		"description":   description,
		"sourceRefName": "refs/heads/" + sourceBranch,
		"targetRefName": "refs/heads/main",
	}
	path := fmt.Sprintf("git/repositories/%s/pullrequests", adoRepo)
	resp, err := s.adoPost(ctx, path, payload)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySnippet))
		return "", 0, fmt.Errorf("rbacinfra: create PR HTTP %d: %s", resp.StatusCode, s.maskPAT(string(snippet)))
	}
	var pr struct {
		PullRequestID int    `json:"pullRequestId"`
		URL           string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		return "", 0, fmt.Errorf("rbacinfra: decode PR response: %w", err)
	}
	prURL := fmt.Sprintf("https://dev.azure.com/%s/%s/_git/%s/pullrequest/%d",
		adoOrg, adoProject, adoRepo, pr.PullRequestID)
	return prURL, pr.PullRequestID, nil
}

// yamlPolicyFile is the wire format of rbac-policy.yaml.
type yamlPolicyFile struct {
	Version       string                       `yaml:"version"`
	DefaultAction string                       `yaml:"defaultAction"`
	ToolGroups    map[string][]string          `yaml:"toolGroups"`
	Roles         map[string]yamlRoleEntry     `yaml:"roles"`
}

type yamlRoleEntry struct {
	AdGroup string `yaml:"adGroup"`
	Allow   struct {
		Groups []string `yaml:"groups"`
		Extra  []string `yaml:"extra"`
	} `yaml:"allow"`
	Deny struct {
		Groups []string `yaml:"groups"`
		Extra  []string `yaml:"extra"`
	} `yaml:"deny"`
}

func parseYAMLPolicy(data []byte) (rbac.RbacPolicy, error) {
	var raw yamlPolicyFile
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return rbac.RbacPolicy{}, fmt.Errorf("rbacinfra: parse YAML: %w", err)
	}

	// Build toolGroups slice.
	tgs := make([]rbac.RbacToolGroup, 0, len(raw.ToolGroups))
	for name, tools := range raw.ToolGroups {
		tgs = append(tgs, rbac.RbacToolGroup{Name: name, Tools: tools})
	}

	// Build roles slice.
	roles := make([]rbac.RbacRoleDefinition, 0, len(raw.Roles))
	for roleName, entry := range raw.Roles {
		adGroups := []string{}
		if entry.AdGroup != "" {
			adGroups = append(adGroups, entry.AdGroup)
		}

		// Synthetic extra groups (allow.extra / deny.extra).
		allowGroups := append([]string{}, entry.Allow.Groups...)
		if len(entry.Allow.Extra) > 0 {
			synName := "__" + roleName + "_allow_extra"
			tgs = append(tgs, rbac.RbacToolGroup{Name: synName, Tools: entry.Allow.Extra})
			allowGroups = append(allowGroups, synName)
		}
		denyGroups := append([]string{}, entry.Deny.Groups...)
		if len(entry.Deny.Extra) > 0 {
			synName := "__" + roleName + "_deny_extra"
			tgs = append(tgs, rbac.RbacToolGroup{Name: synName, Tools: entry.Deny.Extra})
			denyGroups = append(denyGroups, synName)
		}

		roles = append(roles, rbac.RbacRoleDefinition{
			Name:              roleName,
			AdGroups:          adGroups,
			AllowedToolGroups: allowGroups,
			DeniedToolGroups:  denyGroups,
		})
	}

	da := rbac.DefaultAllow
	if raw.DefaultAction == "deny" {
		da = rbac.DefaultDeny
	}

	return rbac.RbacPolicy{
		Version:       raw.Version,
		DefaultAction: da,
		ToolGroups:    tgs,
		Roles:         roles,
	}, nil
}

// compile-time assertion: FilePolicyStore satisfies rbac.PolicyStore.
var _ rbac.PolicyStore = (*FilePolicyStore)(nil)
