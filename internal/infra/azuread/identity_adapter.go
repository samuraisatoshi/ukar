package azuread

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// AzCliRunner abstracts the az-cli subprocess for testability.
// Production: RealAzCliRunner. Tests: inject a fake.
type AzCliRunner interface {
	// RunJSON runs az with args and unmarshals stdout JSON into dst.
	RunJSON(ctx context.Context, dst any, args ...string) error
}

// RealAzCliRunner invokes the actual az binary found in PATH.
type RealAzCliRunner struct{}

// RunJSON executes az with args, reads stdout, and unmarshals into dst.
// Stdout is never logged — only the exit code and a redacted error message.
func (r RealAzCliRunner) RunJSON(ctx context.Context, dst any, args ...string) error {
	cmd := exec.CommandContext(ctx, "az", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Redact stderr — it may contain tenant/subscription details.
		return fmt.Errorf("az-cli: command failed (exit %v); check az login status", cmd.ProcessState.ExitCode())
	}
	if err := json.Unmarshal(stdout.Bytes(), dst); err != nil {
		return fmt.Errorf("az-cli: failed to parse output")
	}
	return nil
}

// graphDoer abstracts the MS Graph HTTP call for testability.
type graphDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// AzureADIdentityAdapter implements rbac.IdentityProvider via az-cli + MS Graph.
//
// Security: AZURE_TENANT_ID is never logged. Bearer token is used in-memory
// only, never stored or logged. Fail-fast if az-cli absent or AZURE_TENANT_ID unset.
type AzureADIdentityAdapter struct {
	tenantID string // never logged, never echoed
	cli      AzCliRunner
	http     graphDoer
}

// NewAzureADIdentityAdapter constructs the adapter.
// Fails fast with a descriptive error (without leaking credential values) when
// AZURE_TENANT_ID is unset or az-cli is not found in PATH.
func NewAzureADIdentityAdapter(cli AzCliRunner, httpClient graphDoer) (*AzureADIdentityAdapter, error) {
	tenantID := os.Getenv("AZURE_TENANT_ID")
	if tenantID == "" {
		return nil, fmt.Errorf("azuread: AZURE_TENANT_ID env var is not set; configure it before starting ukar-core with RBAC enabled")
	}
	if _, err := exec.LookPath("az"); err != nil {
		return nil, fmt.Errorf("azuread: az CLI not found in PATH; install Azure CLI before using RBAC features")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &AzureADIdentityAdapter{
		tenantID: tenantID,
		cli:      cli,
		http:     httpClient,
	}, nil
}

type azTokenResponse struct {
	AccessToken string `json:"accessToken"`
}

type graphMeResponse struct {
	UserPrincipalName string `json:"userPrincipalName"`
	Mail              string `json:"mail"`
}

type graphGroupsResponse struct {
	Value []struct {
		DisplayName string `json:"displayName"`
	} `json:"value"`
}

// ResolveIdentity implements rbac.IdentityProvider.
// It calls az-cli to obtain a fresh MS Graph token, then fetches /me and
// /me/transitiveMemberOf from MS Graph. Fail-fast on any error.
func (a *AzureADIdentityAdapter) ResolveIdentity() (rbac.RbacIdentity, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Get access token via az-cli — never log the token value.
	var tokenResp azTokenResponse
	if err := a.cli.RunJSON(ctx, &tokenResp,
		"account", "get-access-token",
		"--resource", "https://graph.microsoft.com",
		"--tenant", a.tenantID, // tenantID not logged here; passed as arg only
		"--output", "json",
	); err != nil {
		return rbac.RbacIdentity{}, fmt.Errorf("azuread: obtain MS Graph token: %w", err)
	}
	if tokenResp.AccessToken == "" {
		return rbac.RbacIdentity{}, fmt.Errorf("azuread: access token is empty — check az login status")
	}

	// Fetch /me and /me/transitiveMemberOf in sequence.
	// Token is used only as a header value, never logged.
	bearer := "Bearer " + tokenResp.AccessToken

	me, err := a.fetchMe(ctx, bearer)
	if err != nil {
		return rbac.RbacIdentity{}, err
	}

	groups, err := a.fetchGroups(ctx, bearer)
	if err != nil {
		return rbac.RbacIdentity{}, err
	}

	// Wipe token from memory by overwriting (best-effort in Go GC).
	tokenResp.AccessToken = strings.Repeat("*", len(tokenResp.AccessToken))

	return rbac.RbacIdentity{
		UPN:    me.UserPrincipalName,
		Email:  me.Mail,
		Groups: groups,
	}, nil
}

func (a *AzureADIdentityAdapter) fetchMe(ctx context.Context, bearer string) (graphMeResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://graph.microsoft.com/v1.0/me", nil)
	if err != nil {
		return graphMeResponse{}, fmt.Errorf("azuread: build /me request: %w", err)
	}
	req.Header.Set("Authorization", bearer)

	resp, err := a.http.Do(req)
	if err != nil {
		return graphMeResponse{}, fmt.Errorf("azuread: GET /me failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return graphMeResponse{}, fmt.Errorf("azuread: GET /me returned HTTP %d", resp.StatusCode)
	}

	var me graphMeResponse
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		return graphMeResponse{}, fmt.Errorf("azuread: decode /me response: %w", err)
	}
	return me, nil
}

func (a *AzureADIdentityAdapter) fetchGroups(ctx context.Context, bearer string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://graph.microsoft.com/v1.0/me/transitiveMemberOf?$select=displayName&$top=999", nil)
	if err != nil {
		return nil, fmt.Errorf("azuread: build /transitiveMemberOf request: %w", err)
	}
	req.Header.Set("Authorization", bearer)

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("azuread: GET /transitiveMemberOf failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("azuread: GET /transitiveMemberOf returned HTTP %d", resp.StatusCode)
	}

	var grResp graphGroupsResponse
	if err := json.NewDecoder(resp.Body).Decode(&grResp); err != nil {
		return nil, fmt.Errorf("azuread: decode /transitiveMemberOf response: %w", err)
	}

	names := make([]string, 0, len(grResp.Value))
	for _, g := range grResp.Value {
		if g.DisplayName != "" {
			names = append(names, g.DisplayName)
		}
	}
	return names, nil
}

// compile-time assertion: AzureADIdentityAdapter satisfies rbac.IdentityProvider.
var _ rbac.IdentityProvider = (*AzureADIdentityAdapter)(nil)
