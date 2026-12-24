// Package azurecred provides concrete CredentialProvider adapters.
package azurecred

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// PATAdapter validates Azure DevOps Personal Access Tokens.
// Credentials are read from CredentialStore (OS keychain by default) — never from env vars.
type PATAdapter struct {
	org    string
	store  domain.CredentialStore
	client *http.Client
}

// NewPATAdapter constructs a PATAdapter.
func NewPATAdapter(org string, store domain.CredentialStore) *PATAdapter {
	return &PATAdapter{
		org:    org,
		store:  store,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Status checks whether a PAT is stored and valid against ADO.
func (a *PATAdapter) Status(ctx context.Context) (domain.CredentialStatus, error) {
	pat, err := a.readPAT()
	if err != nil {
		return domain.CredentialStatus{
			Type:        domain.CredentialTypePAT,
			Valid:       false,
			MaskedValue: "(not configured)",
			Message:     "no PAT stored — use Settings → Credentials to configure",
		}, nil
	}

	resp, err := a.callConnectionData(ctx, pat)
	if err != nil {
		return domain.CredentialStatus{
			Type:        domain.CredentialTypePAT,
			Valid:       false,
			MaskedValue: domain.Mask(pat),
			Message:     "connectivity check failed — " + err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return domain.CredentialStatus{
			Type:        domain.CredentialTypePAT,
			Valid:       false,
			MaskedValue: domain.Mask(pat),
			Message:     "PAT is invalid or expired (HTTP 401)",
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return domain.CredentialStatus{
			Type:        domain.CredentialTypePAT,
			Valid:       false,
			MaskedValue: domain.Mask(pat),
			Message:     fmt.Sprintf("unexpected ADO response: HTTP %d", resp.StatusCode),
		}, nil
	}

	var body struct {
		AuthenticatedUser struct {
			ProviderDisplayName string `json:"providerDisplayName"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return domain.CredentialStatus{Type: domain.CredentialTypePAT, Valid: false,
			MaskedValue: domain.Mask(pat), Message: "decode error"}, nil
	}

	return domain.CredentialStatus{
		Type:        domain.CredentialTypePAT,
		Valid:       true,
		MaskedValue: domain.Mask(pat),
		Message:     "valid — authenticated as: " + body.AuthenticatedUser.ProviderDisplayName,
	}, nil
}

// Rotate returns instructions to create a new PAT and store it via the Settings UI.
func (a *PATAdapter) Rotate(_ context.Context) (domain.RotateInstruction, error) {
	return domain.RotateInstruction{
		Type: domain.CredentialTypePAT,
		Message: fmt.Sprintf(
			"1. Create a new PAT at https://dev.azure.com/%s/_usersSettings/tokens  "+
				"2. Open Settings → Credentials and paste it in the PAT field for org %s.",
			a.org, a.org,
		),
	}, nil
}

// Test actively measures ADO connectivity latency.
func (a *PATAdapter) Test(ctx context.Context) (domain.TestResult, error) {
	pat, err := a.readPAT()
	if err != nil {
		return domain.TestResult{Type: domain.CredentialTypePAT, OK: false,
			Message: "no PAT stored — use Settings → Credentials to configure"}, nil
	}

	start := time.Now()
	resp, err := a.callConnectionData(ctx, pat)
	latency := time.Since(start).Milliseconds()

	if err != nil {
		return domain.TestResult{
			Type: domain.CredentialTypePAT, OK: false,
			LatencyMs: latency, Message: err.Error(),
		}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return domain.TestResult{
			Type: domain.CredentialTypePAT, OK: false,
			LatencyMs: latency, Message: fmt.Sprintf("HTTP %d", resp.StatusCode),
		}, nil
	}

	var body struct {
		AuthenticatedUser struct {
			ProviderDisplayName string `json:"providerDisplayName"`
		} `json:"authenticatedUser"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)

	return domain.TestResult{
		Type:      domain.CredentialTypePAT,
		OK:        true,
		LatencyMs: latency,
		OrgName:   a.org,
		UserName:  body.AuthenticatedUser.ProviderDisplayName,
		Message:   "ADO connection successful",
	}, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func (a *PATAdapter) readPAT() (string, error) {
	return a.store.Get(domain.Account(domain.CredentialTypePAT, a.org))
}

func (a *PATAdapter) callConnectionData(ctx context.Context, pat string) (*http.Response, error) {
	// connectionData is a legacy endpoint that does not accept an api-version parameter.
	url := fmt.Sprintf("https://dev.azure.com/%s/_apis/connectionData", a.org)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	// Basic auth: ":<PAT>" base64 encoded — PAT never logged.
	encoded := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	req.Header.Set("Authorization", "Basic "+encoded)
	return a.client.Do(req)
}

// compile-time assertion.
var _ domain.CredentialProvider = (*PATAdapter)(nil)
