package azuredevops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)


const (
	adoBaseURL    = "https://dev.azure.com"
	adoAPIVersion = "7.0"
	patEnvVar     = "AZURE_DEVOPS_PAT"

	// maxBodySnippet is the maximum bytes of a non-2xx response body included
	// in error messages — prevents unbounded allocation and limits surface area.
	maxBodySnippet = 256
)

// Config holds the Azure DevOps organisation and project identifiers.
type Config struct {
	// Org is the Azure DevOps organisation name (e.g. "example-org").
	Org string
	// Project is the team project name (e.g. "my-project").
	Project string
}

// Doer is the minimal HTTP interface required by AzureDevOpsSync. *http.Client
// satisfies it. It is declared here so tests can inject a fake without network
// access.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// AzureDevOpsSync sends state updates to the Azure DevOps REST API.
// The PAT is held in memory only for the lifetime of the struct; it is masked
// in all error messages and never echoed in logs.
type AzureDevOpsSync struct {
	cfg    Config
	pat    string // read from AZURE_DEVOPS_PAT; masked in all outputs
	client Doer
}

// NewAzureDevOpsSync constructs an AzureDevOpsSync. It reads AZURE_DEVOPS_PAT
// from the environment at construction time.
//
// Returns an error when:
//   - cfg.Org is empty.
//   - cfg.Project is empty.
//   - AZURE_DEVOPS_PAT env var is not set or is empty.
//
// The error message NEVER contains the PAT value.
func NewAzureDevOpsSync(cfg Config, client Doer) (*AzureDevOpsSync, error) {
	if cfg.Org == "" {
		return nil, fmt.Errorf("azuredevops: Config.Org must not be empty")
	}
	if cfg.Project == "" {
		return nil, fmt.Errorf("azuredevops: Config.Project must not be empty")
	}
	pat := os.Getenv(patEnvVar)
	if pat == "" {
		return nil, fmt.Errorf("azuredevops: %s env var is not set; "+
			"configure a Personal Access Token before calling this constructor", patEnvVar)
	}
	return &AzureDevOpsSync{cfg: cfg, pat: pat, client: client}, nil
}

// Push sends payload as a JSON POST to the Azure DevOps REST endpoint at
// https://dev.azure.com/{org}/{project}/_apis/{apiPath}?api-version=7.0.
//
// The Authorization header is constructed inline per call and not persisted.
// On a non-2xx response the error contains a truncated body with no echo of
// the Authorization header and the PAT masked.
func (a *AzureDevOpsSync) Push(ctx context.Context, apiPath string, payload any) error {
	url := fmt.Sprintf("%s/%s/%s/_apis/%s?api-version=%s",
		adoBaseURL, a.cfg.Org, a.cfg.Project, apiPath, adoAPIVersion)

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("azuredevops: marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("azuredevops: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// Authorization constructed inline — the token never appears outside this call.
	req.Header.Set("Authorization",
		"Basic "+base64.StdEncoding.EncodeToString([]byte(":"+a.pat)))

	resp, err := a.client.Do(req)
	if err != nil {
		// Mask PAT defensively in transport-level error strings.
		return fmt.Errorf("azuredevops: request failed: %s", a.maskPAT(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Fixed-size buffer avoids io.ReadAll → textproto govulncheck false positive (CD-955).
		var buf [maxBodySnippet]byte
		n, _ := resp.Body.Read(buf[:])
		snippet := buf[:n]
		// Mask PAT in body (defence-in-depth: ADO may echo request details).
		return fmt.Errorf("azuredevops: %s returned HTTP %d: %s",
			apiPath, resp.StatusCode, a.maskPAT(string(snippet)))
	}

	return nil
}

// maskPAT replaces any occurrence of the PAT — in both its raw form and the

// base64(":"+pat) form actually sent in the Authorization header — with "***".
// Used in all error paths to prevent accidental credential leakage, including
// when an upstream proxy/gateway reflects the Authorization header value.
func (a *AzureDevOpsSync) maskPAT(s string) string {
	if a.pat == "" {
		return s
	}
	s = strings.ReplaceAll(s, a.pat, "***")
	encoded := base64.StdEncoding.EncodeToString([]byte(":" + a.pat))
	return strings.ReplaceAll(s, encoded, "***")
}
